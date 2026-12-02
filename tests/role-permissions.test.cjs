const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const { test } = require('node:test');
const { createContext, runInContext, Script } = require('node:vm');

const html = readFileSync(resolve(__dirname, '../index.html'), 'utf8');
const settingsScript = html.slice(html.indexOf('    let rolePermissionSettings'), html.indexOf('    async function loadRoles('));
const memberRead = { id: 'members:read', label: 'ดูรายชื่อสมาชิก' };
const roleWrite = { id: 'users:roles:write', label: 'ปรับยศผู้ใช้งาน' };

function node() {
    const listeners = new Map();
    const classes = new Set();
    return {
        listeners,
        classList: {
            toggle: (name, on) => on ? classes.add(name) : classes.delete(name),
            add: name => classes.add(name),
            remove: name => classes.delete(name),
            contains: name => classes.has(name)
        },
        addEventListener: (event, callback) => listeners.set(event, callback)
    };
}

test('the main frontend script parses and the permission editor uses server grants and revisions', async () => {
    const [, script] = Array.from(html.matchAll(/<script>([\s\S]*?)<\/script>/g)).at(-1);
    assert.doesNotThrow(() => new Script(script));

    const admin = { role: 'Admin', revision: 2, permissions: [{ ...memberRead, enabled: true, editable: true }, { ...roleWrite, enabled: false, editable: false }] };
    const guest = { role: 'Guest', revision: 0, permissions: [{ ...memberRead, enabled: false, editable: false }] };
    const select = { ...node(), value: 'Admin' };
    const fields = { ...node(), querySelectorAll: () => [] };
    const save = node();
    const status = node();
    const form = node();
    const elements = {
        'role-permission-select': select,
        'role-permission-fields': fields,
        'save-role-permissions': save,
        'role-permission-status': status,
        'role-permission-form': form,
        'retry-role-permissions': node()
    };
    const requests = [];
    const context = createContext({
        currentUser: { role: 'Owner' },
        toast: { success() {}, error() {}, warning() {}, info() {} },
        document: { getElementById: id => elements[id] },
        escapeHtml: value => value,
        loadAuditLogs: () => {},
        api: async (path, options) => {
            requests.push([path, options && JSON.parse(JSON.stringify(options))]);
            if (!options) return [admin, guest];
            return { ...admin, revision: 3, permissions: admin.permissions.map(item => ({ ...item, enabled: false })) };
        }
    });
    runInContext(settingsScript, context);

    await context.loadRolePermissionSettings();
    assert.match(fields.innerHTML, /members:read"[^>]* checked/);
    assert.match(fields.innerHTML, /users:roles:write"[^>]* disabled/);
    assert.equal(save.disabled, true);

    fields.listeners.get('change')();
    assert.equal(save.disabled, false);
    await form.listeners.get('submit')({ preventDefault() {} });
    assert.deepEqual(requests, [
        ['/role-permissions', undefined],
        ['/role-permissions/Admin', { method: 'PATCH', body: { revision: 2, revoke: ['members:read'] } }]
    ]);
    assert.doesNotMatch(fields.innerHTML, /members:read"[^>]* checked/);
    assert.equal(save.disabled, true);

    select.value = 'Guest';
    select.listeners.get('change')();
    assert.equal(save.classList.contains('hidden'), true);
    assert.match(fields.innerHTML, /members:read"[^>]* disabled/);
});

test('the role dropdown previews enabled permissions for the role currently selected', async () => {
    const select = { ...node(), value: '' };
    const preview = node();
    const context = createContext({
        document: { getElementById: () => node() },
        escapeHtml: value => value,
        api: async () => [
            { role: 'Admin', permissions: [{ ...memberRead, enabled: true }, { ...roleWrite, enabled: false }] },
            { role: 'Guest', permissions: [] }
        ]
    });
    runInContext(settingsScript, context);
    await context.bindUserRolePreview({ querySelector: selector => selector === '#new-user-role' ? select : preview }, 'new-user-role');
    assert.equal(preview.classList.contains('hidden'), true);

    select.value = 'Admin';
    select.listeners.get('change')();
    assert.equal(preview.classList.contains('hidden'), false);
    assert.match(preview.innerHTML, /ดูรายชื่อสมาชิก/);
    assert.doesNotMatch(preview.innerHTML, /ปรับยศผู้ใช้งาน/);

    select.value = 'Guest';
    select.listeners.get('change')();
    assert.match(preview.innerHTML, /Guest ถูกระงับสิทธิ์/);
});
