const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const { test } = require('node:test');
const { createContext, runInContext } = require('node:vm');

const html = readFileSync(resolve(__dirname, '../index.html'), 'utf8');
const start = html.indexOf('    // --- form validation messages (Thai) ---');
const end = html.indexOf('    // --- end form validation messages ---');
assert.ok(start > 0 && end > start, 'validation helper markers must exist in index.html');
const context = createContext({});
runInContext(html.slice(start, end), context);

// A minimal stand-in for an input: only what the helper reads.
function field({ tag = 'INPUT', type = 'text', flags = {}, label = '', title = '', attrs = {} } = {}) {
    const labelNode = label ? { tagName: 'LABEL', textContent: label } : null;
    const parent = { children: labelNode ? [labelNode] : [], parentElement: null };
    return {
        tagName: tag, type, title, parentElement: parent, labels: null,
        validity: flags, minLength: attrs.minLength, maxLength: attrs.maxLength, min: attrs.min, max: attrs.max,
        getAttribute: name => attrs[name] || null
    };
}

test('a missing text field names the field from its label, without the required star', () => {
    const input = field({ flags: { valueMissing: true }, label: 'รหัสผ่าน *' });
    assert.equal(context.thaiValidationMessage(input), 'กรุณากรอกรหัสผ่าน');
});

test('a missing choice asks to select, a missing file to attach, a missing checkbox to tick', () => {
    assert.equal(context.thaiValidationMessage(field({ tag: 'SELECT', flags: { valueMissing: true }, label: 'ยศในระบบ' })), 'กรุณาเลือกยศในระบบ');
    assert.equal(context.thaiValidationMessage(field({ type: 'file', flags: { valueMissing: true } })), 'กรุณาแนบไฟล์');
    assert.equal(context.thaiValidationMessage(field({ type: 'checkbox', flags: { valueMissing: true } })), 'กรุณาติ๊กช่องนี้เพื่อดำเนินการต่อ');
});

test('without a label the message falls back to a generic one', () => {
    assert.equal(context.thaiValidationMessage(field({ flags: { valueMissing: true } })), 'กรุณากรอกข้อมูลในช่องนี้');
});

test('a wrong format uses the field hint when there is one', () => {
    assert.equal(context.thaiValidationMessage(field({ flags: { patternMismatch: true }, title: 'รหัสประจำตัวเป็นตัวเลข 6 หลักพอดี' })), 'รหัสประจำตัวเป็นตัวเลข 6 หลักพอดี');
    assert.equal(context.thaiValidationMessage(field({ flags: { patternMismatch: true } })), 'รูปแบบข้อมูลไม่ถูกต้อง');
});

test('length and range limits are reported in Thai', () => {
    assert.equal(context.thaiValidationMessage(field({ flags: { tooShort: true }, attrs: { minLength: 8 } })), 'ต้องมีอย่างน้อย 8 ตัวอักษร');
    assert.equal(context.thaiValidationMessage(field({ flags: { tooLong: true }, attrs: { maxLength: 200 } })), 'ต้องไม่เกิน 200 ตัวอักษร');
    assert.equal(context.thaiValidationMessage(field({ flags: { rangeUnderflow: true }, attrs: { min: 1 } })), 'ค่าต้องไม่น้อยกว่า 1');
});

test('a valid field produces no message', () => {
    assert.equal(context.thaiValidationMessage(field({ flags: {} })), '');
});
