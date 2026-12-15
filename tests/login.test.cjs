const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const { test } = require('node:test');
const { createContext, runInContext } = require('node:vm');

const html = readFileSync(resolve(__dirname, '../index.html'), 'utf8');
const appScript = [...html.matchAll(/<script>([\s\S]*?)<\/script>/g)].at(-1)[1];
const authScript = appScript.split('    // CLIENT CACHE & APP STATE')[0];
const loginView = html.slice(html.indexOf('<div id="view-unauth"'), html.indexOf('<div id="view-denied"'));
const location = { origin: 'https://oig.example', protocol: 'https:', pathname: '/', search: '', hash: '' };
const [ , submitAction ] = loginView.match(/<form\b[^>]*onsubmit="([^"]+)"/);
const [ , discordAction ] = loginView.match(/<button\b[^>]*onclick="(loginDiscord\(\))"/);
const [ , passkeyAction ] = loginView.match(/<button\b[^>]*onclick="(loginWithPasskey\(event\))"/);

function loadApp(fetch, pageLocation = location, device) {
    const elements = {
        'login-passkey': { disabled: false },
        'login-password-submit': { disabled: false },
        'login-password': { value: 'synthetic test password' },
        'password-login-form': { querySelectorAll: () => [] },
        login_police_id: { value: '0012' }
    };
    const PublicKeyCredential = {
        parseRequestOptionsFromJSON: options => options,
        parseCreationOptionsFromJSON: options => options
    };
    const context = createContext({
        fetch, FormData, Headers, URLSearchParams, PublicKeyCredential,
        event: { preventDefault() {} },
        navigator: { credentials: device },
        document: { getElementById: id => elements[id] },
        localStorage: { getItem: () => null, removeItem() {} },
        window: { location: { ...pageLocation }, isSecureContext: true, PublicKeyCredential }
    });
    runInContext(authScript, context);
    return context;
}

test('the login card offers a password first and keeps Discord and Passkey available', () => {
    assert.match(loginView, /<input\b[^>]*id="login_police_id"/);
    assert.match(loginView, /<input\b[^>]*type="password"[^>]*id="login-password"/);
    assert.match(loginView, /<button\b[^>]*type="submit"[^>]*id="login-password-submit"/);
    const context = loadApp();
    runInContext(discordAction, context);
    assert.equal(context.window.location.href, '/api/v1/auth/discord/login?return_to=https%3A%2F%2Foig.example%2F');
});

test('each password field has an independent button that can show and hide its value', () => {
    const context = loadApp();
    const fieldIDs = ['login-password', 'password-settings-current', 'password-settings-new', 'password-settings-confirm'];
    const fields = Object.fromEntries(fieldIDs.map(id => [id, { type: 'password', value: 'a test value' }]));
    context.document.getElementById = id => fields[id];
    const controls = fieldIDs.map(id => {
        assert.match(html, new RegExp(`<button[^>]*type="button"[^>]*aria-controls="${id}"[^>]*aria-pressed="false"[^>]*togglePasswordVisibility`));
        const attributes = new Map([['aria-controls', id], ['aria-pressed', 'false']]);
        const classes = new Set(['fa-eye']);
        return {
            getAttribute: name => attributes.get(name),
            setAttribute: (name, value) => attributes.set(name, value),
            querySelector: () => ({ classList: { toggle: (name, show) => show ? classes.add(name) : classes.delete(name) } }),
            classes
        };
    });

    const newPasswordEye = controls[2];
    context.togglePasswordVisibility(newPasswordEye);
    assert.equal(fields['password-settings-new'].type, 'text');
    assert.equal(fields['password-settings-confirm'].type, 'password');
    assert.equal(newPasswordEye.getAttribute('aria-pressed'), 'true');
    assert.ok(newPasswordEye.classes.has('fa-eye-slash'));

    context.maskPasswordFields({ querySelectorAll: () => [newPasswordEye] });
    assert.equal(fields['password-settings-new'].type, 'password');
    assert.equal(fields['password-settings-new'].value, 'a test value');
    assert.equal(newPasswordEye.getAttribute('aria-pressed'), 'false');
    assert.ok(newPasswordEye.classes.has('fa-eye'));
});

test('the main form submits a password and opens the authenticated view', async () => {
    const user = { name: 'Test user', role: 'Admin' };
    const requests = [];
    const context = loadApp(async (url, options) => {
        requests.push({ url, method: options.method, body: JSON.parse(options.body) });
        return { ok: true, status: 200, json: async () => ({ data: user }) };
    });
    const displayedUsers = [];
    context.showAuthenticatedView = actor => displayedUsers.push(actor);
    context.showUnauthenticatedView = message => assert.equal(message, undefined);

    await runInContext(submitAction, context);

    assert.deepEqual(requests, [{ url: '/api/v1/auth/password/login', method: 'POST', body: { policeId: '0012', password: 'synthetic test password' } }]);
    assert.deepEqual(displayedUsers, [user]);
    assert.equal(context.window.location.href, undefined);
});

test('the Passkey button requests a passkey and opens the authenticated view', async () => {
    const user = { name: 'Test user', role: 'Admin' };
    const publicKey = { challenge: 'abc' };
    const credential = { id: 'test-credential', type: 'public-key' };
    const requests = [];
    const context = loadApp(async (url, options) => {
        assert.equal(options.credentials, 'include');
        requests.push({ url, body: JSON.parse(options.body) });
        return { ok: true, status: 200, json: async () => ({ data: requests.length === 1 ? { publicKey } : user }) };
    }, location, { get: async request => {
        assert.equal(request.publicKey, publicKey);
        return { toJSON: () => credential };
    } });
    const displayedUsers = [];
    context.showAuthenticatedView = actor => displayedUsers.push(actor);
    context.showUnauthenticatedView = message => assert.equal(message, undefined);

    await runInContext(passkeyAction, context);

    assert.deepEqual(requests, [
        { url: '/api/v1/auth/passkey/login/begin', body: { policeId: '0012' } },
        { url: '/api/v1/auth/passkey/login/finish', body: credential }
    ]);
    assert.deepEqual(displayedUsers, [user]);
    assert.equal(context.window.location.href, undefined);
});

test('a user who cancels the authenticator does not submit an assertion or open Discord', async () => {
    const requests = [];
    const context = loadApp(async url => {
        requests.push(url);
        return { ok: true, status: 200, json: async () => ({ data: { publicKey: { challenge: 'abc' } } }) };
    }, location, { get: async () => { throw Object.assign(new Error('cancelled'), { name: 'NotAllowedError' }); } });
    const messages = [];
    context.showUnauthenticatedView = message => messages.push(message);
    context.showAuthenticatedView = () => assert.fail('authenticated without an assertion');

    await runInContext(passkeyAction, context);

    assert.deepEqual(requests, ['/api/v1/auth/passkey/login/begin']);
    assert.match(messages.at(-1), /Passkey ไม่สำเร็จ/);
    assert.equal(context.window.location.href, undefined);
});

test('password settings reject mismatches and submit only the confirmed password', async () => {
    const requests = [];
    const user = { policeId: '0012', role: 'Owner', hasPassword: true };
    const context = loadApp(async (url, options) => {
        requests.push({ url, method: options.method, body: JSON.parse(options.body) });
        return { ok: true, status: 200, json: async () => ({ data: user }) };
    });
    const fields = {
        'password-settings-new': { value: 'synthetic test password' },
        'password-settings-confirm': { value: 'does not match' },
        'password-settings-current': { value: '' },
        'password-settings-save': { disabled: false },
        'password-settings-error': { classList: { add() {}, remove() {} } },
        'password-status': {},
        'toggle-password-settings': { focus() {} }
    };
    context.document.getElementById = id => fields[id];
    context.closePasswordForm = () => { fields['password-settings-new'].value = ''; };
    context.renderPasswordSettings = () => {};

    await runInContext('savePassword(event)', context);
    assert.deepEqual(requests, []);
    assert.match(fields['password-settings-error'].innerText, /ไม่ตรงกัน/);

    fields['password-settings-confirm'].value = fields['password-settings-new'].value = 'ก';
    await runInContext('savePassword(event)', context);
    assert.deepEqual(requests, []);
    assert.match(fields['password-settings-error'].innerText, /8–128/);

    runInContext('currentUser = { passwordMinLength: 1 }', context);
    await runInContext('savePassword(event)', context);
    assert.deepEqual(requests, [{ url: '/api/v1/auth/password', method: 'PATCH', body: { password: 'ก', currentPassword: '' } }]);
    assert.equal(fields['password-settings-new'].value, '');
    assert.match(fields['password-status'].innerText, /บันทึกรหัสผ่านแล้ว/);
});

test('registration sends the browser credential back to OIG', async () => {
    const publicKey = { challenge: 'register-challenge' };
    const credential = { id: 'registered-credential', type: 'public-key' };
    const requests = [];
    const context = loadApp(async (url, options) => {
        requests.push({ url, body: options.body ? JSON.parse(options.body) : undefined });
        return { ok: true, status: 200, json: async () => ({ data: { publicKey } }) };
    }, location, { create: async request => {
        assert.equal(request.publicKey, publicKey);
        return { toJSON: () => credential };
    } });

    await runInContext('completePasskeyCeremony(true)', context);

    assert.deepEqual(requests, [
        { url: '/api/v1/auth/passkey/register/begin', body: undefined },
        { url: '/api/v1/auth/passkey/register/finish', body: credential }
    ]);
});

test('an unregistered Discord account returns to sign-in with a readable error', async () => {
    const context = loadApp(async url => {
        assert.equal(url, '/api/v1/auth/me');
        return { status: 401 };
    }, { ...location, search: '?discord_login_error=account_not_registered&tab=home', hash: '#top' });
    let replacedURL;
    context.window.history = { replaceState: (_state, _title, url) => { replacedURL = url; } };
    const messages = [];
    context.showUnauthenticatedView = message => messages.push(message);

    await runInContext('resolveAuth()', context);

    assert.match(messages.at(-1), /บัญชี Discord นี้ยังไม่มีสิทธิ์/);
    assert.equal(replacedURL, '/?tab=home#top');
});

test('a Discord login that lost its session or was cancelled returns to sign-in with a readable error', async () => {
    for (const [code, expected] of [['session_expired', /หมดเวลาหรือถูกเปิดซ้ำ/], ['discord_cancelled', /ยกเลิกการเข้าสู่ระบบด้วย Discord/], ['discord_rate_limited', /Discord จำกัดการเชื่อมต่อ/]]) {
        const context = loadApp(async () => ({ status: 401 }), { ...location, search: `?discord_login_error=${code}`, hash: '' });
        context.window.history = { replaceState() {} };
        const messages = [];
        context.showUnauthenticatedView = message => messages.push(message);

        await runInContext('resolveAuth()', context);

        assert.match(messages.at(-1), expected);
    }
});

test('a temporary password is described as valid until its end time, then as expired', () => {
    const context = loadApp(async () => ({ status: 401 }));
    const notes = JSON.parse(runInContext(`JSON.stringify([
        temporaryPasswordNote('2026-12-22T09:00:00Z', Date.parse('2026-12-15T09:00:00Z')),
        temporaryPasswordNote('2026-12-22T09:00:00Z', Date.parse('2026-12-22T09:00:00Z')),
        temporaryPasswordNote(undefined),
        temporaryPasswordNote('not a date')
    ])`, context));

    assert.deepEqual(notes, ['ใช้ได้ถึง 22/12/26 16:00', 'หมดอายุเมื่อ 22/12/26 16:00', '', '']);
});

test('a file preview explains how to open OIG without attempting authentication', async () => {
    let requests = 0;
    const context = loadApp(() => { requests++; }, {
        protocol: 'file:', origin: 'null', pathname: '/index.html', search: ''
    });
    const messages = [];
    context.showUnauthenticatedView = message => messages.push(message);

    await runInContext('resolveAuth()', context);
    await runInContext(submitAction, context);
    runInContext(discordAction, context);

    assert.equal(requests, 0);
    assert.equal(context.window.location.href, undefined);
    assert.equal(messages.length, 3);
    for (const message of messages) assert.match(message, /เปิดจากไฟล์/);
});
