const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const { test } = require('node:test');
const { createContext, runInContext } = require('node:vm');

const html = readFileSync(resolve(__dirname, '../index.html'), 'utf8');
const [ , addUserAction ] = html.match(/id="add-user-button"\s+onclick="([^"]+)"/);
const start = html.indexOf('    function renderRoles(');
const end = html.indexOf('    async function loadAuditLogs(', start);
const newUserScript = html.slice(start, end);

test('the Owner form creates an account and links its Police ID in the same request', async () => {
    const submitted = [];
    const refreshed = [];
    const fields = {
        '#new-user-discord-id': { value: '100000000000000001' },
        '#new-user-name': { value: ' เจ้าหน้าที่ทดสอบ ' },
        '#new-user-police-id': { value: ' 0012 ' },
        '#new-user-role': { value: 'Admin' }
    };
    const context = createContext({
        toast: { success() {}, error() {}, warning() {}, info() {} },
                currentUser: { role: 'Owner' },
        api: async (path, request) => {
            submitted.push([path, JSON.parse(JSON.stringify(request))]);
            return { id: 'usr_test' };
        },
        invalidateCache() {},
        loadRoles: async force => refreshed.push(['users', force]),
        loadAuditLogs: async force => refreshed.push(['auditLogs', force]),
        Swal: {
            fire: async options => {
                if (typeof options === 'string') return;
                assert.match(options.html, /<label for="new-user-police-id"/);
                assert.match(options.html, /<select id="new-user-role" data-custom-select/);
                assert.equal(options.customClass.confirmButton, 'user-settings-confirm');
                return { isConfirmed: Boolean(await options.preConfirm()) };
            },
            getPopup: () => ({ querySelector: selector => fields[selector] }),
            showValidationMessage: message => assert.fail(message)
        }
    });

    runInContext(newUserScript, context);
    await runInContext(addUserAction, context);

    assert.deepEqual(submitted, [['/users', {
        method: 'POST',
        body: { discordId: '100000000000000001', name: 'เจ้าหน้าที่ทดสอบ', policeId: '0012', role: 'Admin' }
    }]]);
    assert.deepEqual(refreshed, [['users', true], ['auditLogs', true]]);
});

test('Admin can add users without binding a Police ID or assigning Screener', async () => {
    const submitted = [];
    const fields = {
        '#new-user-discord-id': { value: '100000000000000002' },
        '#new-user-name': { value: '' },
        '#new-user-role': { value: 'Admin' }
    };
    const context = createContext({
        toast: { success() {}, error() {}, warning() {}, info() {} },
                currentUser: { role: 'Admin' },
        api: async (path, request) => {
            submitted.push([path, JSON.parse(JSON.stringify(request))]);
            return { id: 'usr_test' };
        },
        invalidateCache() {}, loadRoles: async () => {}, loadAuditLogs() {},
        Swal: {
            fire: async options => {
                if (typeof options === 'string') return;
                assert.doesNotMatch(options.html, /new-user-police-id|value="Screener"/);
                return { isConfirmed: Boolean(await options.preConfirm()) };
            },
            getPopup: () => ({ querySelector: selector => fields[selector] }),
            showValidationMessage: message => assert.fail(message)
        }
    });

    runInContext(newUserScript, context);
    await runInContext(addUserAction, context);

    assert.deepEqual(submitted, [['/users', { method: 'POST', body: { discordId: '100000000000000002', name: '', role: 'Admin' } }]]);
});

test('role changes apply only to eligible existing rows and patch the selected account', async () => {
    const submitted = [];
    const table = {};
    const users = [
        { id: 'usr_admin', discordId: '100000000000000001', name: 'Test Officer', role: 'Admin' },
        { id: 'usr_owner', discordId: '100000000000000002', name: 'Test Owner', role: 'Owner' },
        { id: 'usr_screener', discordId: '100000000000000003', name: 'Test Screener', role: 'Screener' }
    ];
    const context = createContext({
        toast: { success() {}, error() {}, warning() {}, info() {} },
                currentUser: { id: 'usr_actor', role: 'Admin' },
        OIG_CACHE: { users },
        document: { getElementById: id => id === 'usersListTable' ? table : { classList: { toggle() {} } } },
        escapeHtml: value => String(value ?? ''),
        api: async (path, request) => {
            submitted.push([path, JSON.parse(JSON.stringify(request))]);
            return { id: 'usr_admin' };
        },
        invalidateCache() {}, loadRoles: async () => {}, loadAuditLogs() {},
        Swal: {
            fire: async options => {
                if (typeof options === 'string') return;
                assert.match(options.html, /<select id="edit-user-role" data-custom-select/);
                assert.doesNotMatch(options.html, /value="Admin"|value="Owner"|value="Screener"/);
                return { isConfirmed: Boolean(await options.preConfirm()) };
            },
            getPopup: () => ({ querySelector: () => ({ value: 'Guest' }) }),
            showValidationMessage: message => assert.fail(message)
        }
    });

    runInContext(newUserScript, context);
    context.renderRoles(users);
    assert.deepEqual([...table.innerHTML.matchAll(/data-role-user="([^"]+)"/g)].map(match => match[1]), ['usr_admin']);
    assert.doesNotMatch(html, /id="role-update-controls"/);

    await table.onclick({ target: { closest: selector => selector.includes('data-role-user') ? { dataset: { roleUser: 'usr_admin' } } : null } });

    assert.deepEqual(submitted, [['/users/usr_admin/role', { method: 'PATCH', body: { role: 'Guest' } }]]);
});

test('the Owner row can be renamed even though its role is locked', async () => {
    const owner = { id: 'usr_owner', name: 'Old Owner', role: 'Owner', policeId: '0012' };
    const table = {};
    const requests = [];
    const renderedNames = [];
    const context = createContext({
        toast: { success() {}, error() {}, warning() {}, info() {} },
                currentUser: { ...owner },
        OIG_CACHE: { users: [owner] },
        document: { getElementById: id => id === 'usersListTable' ? table : { classList: { toggle() {} } } },
        escapeHtml: value => String(value ?? ''),
        api: async (path, request) => {
            requests.push([path, JSON.parse(JSON.stringify(request))]);
            return { ...owner, name: 'New Owner' };
        },
        renderSignedInUserName: actor => renderedNames.push(actor.name),
        invalidateCache() {}, loadRoles: async () => {}, loadAuditLogs() {},
        Swal: {
            fire: async options => {
                if (typeof options === 'string') return;
                assert.equal(options.inputValue, 'Old Owner');
                assert.match(options.inputValidator('  '), /กรอกชื่อบัญชี/);
                return { isConfirmed: true, value: await options.preConfirm('  New Owner ') };
            },
            showValidationMessage: message => assert.fail(message)
        }
    });

    runInContext(newUserScript, context);
    context.renderRoles([owner]);
    assert.match(table.innerHTML, /data-name-user="usr_owner"/);
    assert.match(table.innerHTML, /fa-lock/);
    assert.doesNotMatch(table.innerHTML, /data-role-user/);
    await table.onclick({ target: { closest: selector => selector.includes('data-name-user') ? { dataset: { nameUser: 'usr_owner' } } : null } });

    assert.deepEqual(requests, [['/users/usr_owner/name', { method: 'PATCH', body: { name: 'New Owner' } }]]);
    assert.deepEqual(renderedNames, ['New Owner']);
});

test('a duplicate Police ID keeps the add-user form open with an error', async () => {
    const messages = [];
    const fields = {
        '#new-user-discord-id': { value: '100000000000000001' },
        '#new-user-name': { value: '' },
        '#new-user-police-id': { value: '0012' },
        '#new-user-role': { value: 'Admin' }
    };
    const context = createContext({
        toast: { success() {}, error() {}, warning() {}, info() {} },
                currentUser: { role: 'Owner' },
        api: async () => { throw Object.assign(new Error('conflict'), { status: 409 }); },
        invalidateCache: () => assert.fail('the rejected request must not report success'),
        Swal: {
            fire: async options => {
                assert.equal(await options.preConfirm(), false);
                return { isConfirmed: false };
            },
            getPopup: () => ({ querySelector: selector => fields[selector] }),
            showValidationMessage: message => messages.push(message)
        }
    });

    runInContext(newUserScript, context);
    await runInContext(addUserAction, context);

    assert.deepEqual(messages, ['Discord ID หรือ Police ID นี้ถูกใช้แล้ว']);
    assert.equal(fields['#new-user-police-id'].value, '0012');
});
