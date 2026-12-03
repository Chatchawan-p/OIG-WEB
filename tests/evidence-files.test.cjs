const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const { test } = require('node:test');
const { createContext, runInContext } = require('node:vm');

const html = readFileSync(resolve(__dirname, '../index.html'), 'utf8');
// The pure helpers: from the limits up to the problem messages.
const helpers = html.slice(html.indexOf('    const PEN_MAX_FILES = 10;'), html.indexOf('    const EVIDENCE_PROBLEMS = {'));
assert.ok(helpers.includes('function mergeEvidenceFiles('), 'evidence helpers were not found in index.html');

const context = createContext({});
runInContext(`${helpers}\nthis.mergeEvidenceFiles = mergeEvidenceFiles; this.penaltyEvidenceUrls = penaltyEvidenceUrls; this.MAX = PEN_MAX_FILES;`, context);
const { mergeEvidenceFiles, penaltyEvidenceUrls, MAX } = context;

const image = (name, size = 1000, type = 'image/png') => ({ name, size, type });

test('images add up instead of replacing each other', () => {
    const first = mergeEvidenceFiles([], [image('a.png')]);
    const second = mergeEvidenceFiles(first.files, [image('b.png'), image('c.webp', 10, 'image/webp')]);
    assert.deepEqual(second.files.map(f => f.name), ['a.png', 'b.png', 'c.webp']);
    assert.equal(second.problems.length, 0);
});

test('files that are not JPEG, PNG or WebP, or are over 5 MB, are left out with a reason', () => {
    const result = mergeEvidenceFiles([], [image('ok.png'), image('doc.pdf', 10, 'application/pdf'), image('big.png', 5 * 1024 * 1024 + 1), image('ok2.jpg', 10, 'image/jpeg')]);
    assert.deepEqual(result.files.map(f => f.name), ['ok.png', 'ok2.jpg']);
    assert.deepEqual([...result.problems].sort(), ['size', 'type']);
    assert.equal(mergeEvidenceFiles([], [image('edge.png', 5 * 1024 * 1024)]).files.length, 1);
});

test('no more than ten images are kept', () => {
    const many = Array.from({ length: MAX + 3 }, (_, i) => image(`${i}.png`));
    const result = mergeEvidenceFiles([], many);
    assert.equal(result.files.length, MAX);
    assert.deepEqual([...result.problems], ['count']);
    assert.equal(result.files[MAX - 1].name, `${MAX - 1}.png`);
    // The list that was passed in is never changed.
    const current = [image('x.png')];
    mergeEvidenceFiles(current, [image('y.png')]);
    assert.equal(current.length, 1);
});

test('the history lists every image, and still understands the older single-image shape', () => {
    assert.deepEqual([...penaltyEvidenceUrls({ evidence: [{ id: 'a', url: '/api/v1/evidence/a' }, { id: 'b', url: '/api/v1/evidence/b' }], evidenceUrl: '/api/v1/evidence/a' })], ['/api/v1/evidence/a', '/api/v1/evidence/b']);
    assert.deepEqual([...penaltyEvidenceUrls({ evidenceUrl: '/api/v1/evidence/old' })], ['/api/v1/evidence/old']);
    assert.deepEqual([...penaltyEvidenceUrls({ evidence: [{ url: 'https://example.com/a.png' }] })], ['https://example.com/a.png']);
    assert.deepEqual([...penaltyEvidenceUrls({})], []);
});

test('an announcement leaves room for its links: the limit can be lowered', () => {
    const result = mergeEvidenceFiles([image('a.png')], [image('b.png'), image('c.png'), image('d.png')], 3);
    assert.deepEqual(result.files.map(f => f.name), ['a.png', 'b.png', 'c.png']);
    assert.deepEqual([...result.problems], ['count']);
    assert.equal(mergeEvidenceFiles([], [image('a.png')], 0).files.length, 0);
});
