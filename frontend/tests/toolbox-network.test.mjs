import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import ts from 'typescript';

const source = readFileSync(new URL('../src/views/toolbox/network/validation.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext } });
const { validNetworkTarget, validResolver, historyParams, copyableOutput } = await import(
    'data:text/javascript;base64,' + Buffer.from(outputText).toString('base64')
);

for (const [tool, target, expected] of [
    ['ping', '999.0.0.1', false],
    ['http', 'https://例子.com', true],
    ['ping', '2001:db8::1', true],
    ['traceroute', 'example.org.', true],
    ['ping', 'bad-.example', false],
    ['ping', 'a..b', false],
    ['ping', 'a'.repeat(64) + '.test', false],
    ['dns', '_dmarc.example.org', true],
    ['dns', '_acme-challenge.example.org.', true],
    ['dns', '192.0.2.1', false],
    ['dns', '::1', false],
    ['http', 'https://[::1]:8443/path?q=1', true],
    ['http', 'http://localhost', true],
    ['http', 'https://user@example.org', false],
    ['http', 'https://example.org:0', false],
    ['http', 'https://example.org:99999', false],
    ['http', 'ftp://example.org', false],
]) {
    test(tool + ' ' + target, () => assert.equal(validNetworkTarget(tool, target), expected));
}

test('custom resolvers accept IP literals only', () => {
    for (const host of ['192.0.2.1', '2001:db8::1']) assert.equal(validResolver(host), true);
    for (const host of ['localhost', 'example.test', '192.0.2.256', '[::1]:53'])
        assert.equal(validResolver(host), false);
});

test('HTTP history stores only the origin and copy omits private headers', () => {
    const params = {
        type: 'http',
        target: 'https://example.test:8443/private?token=secret#frag',
        followRedirects: true,
    };
    assert.deepEqual(historyParams(params), { ...params, target: 'https://example.test:8443' });
    const headers = 'HTTP/1.1 302 Found\nLocation: /secret\nSet-Cookie: secret\nX-Key: secret\nContent-Length: 0';
    assert.equal(copyableOutput('http', headers), 'HTTP/1.1 302 Found\nContent-Length: 0');
});

test('stream consumes split chunks once and retains the final result', async () => {
    const src = readFileSync(new URL('../src/api/modules/network-stream.ts', import.meta.url), 'utf8');
    const js = ts.transpileModule(src, { compilerOptions: { module: ts.ModuleKind.ESNext } }).outputText;
    const { networkStream } = await import('data:text/javascript;base64,' + Buffer.from(js).toString('base64'));
    const chunks = [];
    const read = networkStream((chunk) => chunks.push(chunk));
    const text =
        'event:message\ndata:{"chunk":"first\\n"}\n\ndata:{"chunk":"第二行"}\r\n\r\ndata:{"result":{"status":"completed"}}\n\n';
    for (let i = 0; i < text.length; i++) read(text.slice(0, i));
    assert.deepEqual(read(text), { status: 'completed' });
    assert.deepEqual(chunks, ['first\n', '第二行']);
});
