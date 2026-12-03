const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const { test } = require('node:test');
const { createContext, runInContext } = require('node:vm');

const html = readFileSync(resolve(__dirname, '../index.html'), 'utf8');
// Employment-status helpers: from the STATUS_KIND constant up to the select refresher.
const statusHelpers = html.slice(html.indexOf("    const STATUS_KIND = 'employmentStatus';"), html.indexOf('    // Generation ranges are stored as'));
// The editor's pure helpers: the dirty check and the smallest PATCH body.
const dirtyCheck = html.slice(html.indexOf('    function optionIsDirty('), html.indexOf('    function optionThumbHtml('));
const delta = html.slice(html.indexOf('    function optionDelta('), html.indexOf("    optionKindSelect.addEventListener('change'"));

function sandbox(formOptions) {
    const context = createContext({
        formOptions,
        // The vm context has no DOM: a minimal Option that records the extra marker.
        Option: function Option(text, value) { return { text, value, extra: false, setAttribute() { this.extra = true; } }; },
        optionListOf: kind => formOptions?.find(list => list.kind === kind)
    });
    runInContext(`${statusHelpers}\n${dirtyCheck}\n${delta}\nthis.employmentInfo = employmentInfo; this.optionDelta = optionDelta; this.optionChangeSummary = optionChangeSummary; this.optionIsDirty = optionIsDirty; this.fillStatusSelect = fillStatusSelect; this.disciplineNames = disciplineNames; this.fillDisciplineSelect = fillDisciplineSelect;`, context);
    return context;
}

const lists = [{ kind: 'employmentStatus', items: [{ name: 'ลาออก', ends: true }, { name: 'ฝึกงาน' }] }];

test('built-in statuses keep their meaning and extras follow their own type', () => {
    const { employmentInfo } = sandbox(lists);
    assert.deepEqual({ ...employmentInfo('รับราชการ') }, { name: 'รับราชการ', label: 'รับราชการอยู่', tone: 'active', ended: false });
    assert.equal(employmentInfo('พักราชการ').tone, 'suspended');
    assert.equal(employmentInfo('ปลดราชการ').ended, true);
    assert.equal(employmentInfo('').tone, 'active');
    assert.deepEqual({ ...employmentInfo('ลาออก') }, { name: 'ลาออก', label: 'ลาออก', tone: 'ended', ended: true });
    assert.deepEqual({ ...employmentInfo('ฝึกงาน') }, { name: 'ฝึกงาน', label: 'ฝึกงาน', tone: 'other', ended: false });
    // An unknown or not-yet-loaded status is still shown as saved, never as ended.
    assert.deepEqual({ ...sandbox(null).employmentInfo('เกษียณ') }, { name: 'เกษียณ', label: 'เกษียณ', tone: 'other', ended: false });
});

test('the editor sends the "ends service" flag for new statuses and for changes only', () => {
    const { optionDelta, optionIsDirty } = sandbox(lists);
    const saved = lists[0].items;
    const same = [{ name: 'ลาออก', image: '', orig: 'ลาออก', ends: true }, { name: 'ฝึกงาน', image: '', orig: 'ฝึกงาน', ends: false }];
    assert.equal(optionIsDirty('employmentStatus', same), false);
    assert.deepEqual({ ...optionDelta(saved, same) }, {});

    const flipped = [same[0], { ...same[1], ends: true }];
    assert.equal(optionIsDirty('employmentStatus', flipped), true);
    assert.equal(JSON.stringify(optionDelta(saved, flipped)), JSON.stringify({ update: [{ name: 'ฝึกงาน', ends: true }] }));

    const added = [...same, { name: 'เกษียณ', image: '', orig: '', ends: true }, { name: 'ทดลองงาน', image: '', orig: '', ends: false }];
    assert.equal(JSON.stringify(optionDelta(saved, added)), JSON.stringify({ add: [{ name: 'เกษียณ', ends: true }, { name: 'ทดลองงาน' }] }));
});

test('the ends flag does not make other lists look edited', () => {
    const { optionIsDirty } = sandbox([{ kind: 'rank', items: [{ name: 'พล.ต.ต.' }] }]);
    assert.equal(optionIsDirty('rank', [{ name: 'พล.ต.ต.', image: '', orig: 'พล.ต.ต.', ends: true }]), false);
});

test('status selects keep the built-ins, swap the extras and keep the selection', () => {
    const { fillStatusSelect } = sandbox(lists);
    const options = [{ value: '', dataset: {} }, { value: 'รับราชการ' }, { value: 'พักราชการ' }, { value: 'ปลดราชการ' }].map(o => ({ ...o, extra: false }));
    const select = {
        id: 'filterEmployment',
        value: 'ฝึกงาน',
        options,
        querySelectorAll: () => options.filter(o => o.extra).map(o => ({ remove: () => options.splice(options.indexOf(o), 1) })),
        add: option => options.push(option)
    };
    fillStatusSelect(select, lists[0].items);
    assert.deepEqual(options.map(o => o.value), ['', 'รับราชการ', 'พักราชการ', 'ปลดราชการ', 'ลาออก', 'ฝึกงาน']);
    assert.equal(select.value, 'ฝึกงาน');
    // A filter falls back to "all" when its status is no longer offered.
    select.value = 'เกษียณ';
    fillStatusSelect(select, lists[0].items);
    assert.equal(select.value, '');
});


test('discipline level names fall back to the defaults and feed the filter with card markers', () => {
    assert.deepEqual([...sandbox(null).disciplineNames()], ['ปกติ', 'ใบเหลือง', 'ใบส้ม', 'ใบแดง']);
    const renamed = [{ kind: 'disciplineLevel', items: [{ name: 'ไม่มีใบ' }, { name: 'เตือน' }] }];
    const { disciplineNames, fillDisciplineSelect } = sandbox(renamed);
    // A short or missing list never leaves a level without a name.
    assert.deepEqual([...disciplineNames()], ['ไม่มีใบ', 'เตือน', 'ใบส้ม', 'ใบแดง']);

    const options = [{ value: '', text: 'ทุกระดับโทษ' }];
    const select = {
        value: '2',
        options,
        add: option => options.push(option)
    };
    Object.defineProperty(select, 'value', { get: () => select._v ?? '2', set: v => { select._v = v; } });
    options.slice = Array.prototype.slice;
    select.options = new Proxy(options, { get: (target, key) => key === 'slice' ? () => target.slice(1).map(o => ({ ...o, remove: () => target.splice(target.indexOf(o), 1) })) : target[key] });
    fillDisciplineSelect(select);
    assert.deepEqual(options.map(o => o.text), ['ทุกระดับโทษ', 'ไม่มีใบ (0 ใบ)', 'เตือน (1 ใบ)', 'ใบส้ม (2 ใบ)', 'ใบแดง (3 ใบขึ้นไป)']);
    assert.deepEqual(options.slice(1).map(o => o.value), ['0', '1', '2', '3']);
    assert.equal(select.value, '2');
});

test('the save toast says what changed, then the new total', () => {
    const { optionChangeSummary } = sandbox(null);
    assert.equal(optionChangeSummary({ add: [{ name: 'ทดสอบ' }] }, 18), 'เพิ่ม "ทดสอบ" · ทั้งหมด 18 รายการ');
    assert.equal(optionChangeSummary({ add: [{ name: 'a' }, { name: 'b' }], update: [{ name: 'c' }], remove: ['d'] }, 9), 'เพิ่ม 2 · แก้ไข 1 · ลบ 1 · ทั้งหมด 9 รายการ');
    assert.equal(optionChangeSummary({ order: ['x', 'y'] }, 2), 'จัดลำดับใหม่ · ทั้งหมด 2 รายการ');
});
