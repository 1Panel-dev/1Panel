import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import test from 'node:test';
import { createI18n } from 'vue-i18n';
import { isPrivateIPAddress } from '../src/views/website/ssl/dns-record/validation.ts';

const read = (path) => readFileSync(new URL(path, import.meta.url), 'utf8');

const DNS_KEYS = [
    'dnsRecordManage',
    'dnsRecordAccount',
    'dnsRecordZone',
    'dnsRecordHost',
    'dnsRecordValue',
    'dnsRecordTTL',
    'dnsRecordPriority',
    'dnsRecordProxied',
    'dnsRecordRemark',
    'dnsRecordCreate',
    'dnsRecordNoAccount',
    'dnsRecordHostHelper',
    'dnsRecordUseIP',
    'dnsRecordUseIPMismatch',
    'dnsRecordUseIPEmpty',
    'dnsRecordUseIPTip',
    'dnsRecordUseIPPrivate',
    'dnsRecordValueHelper',
    'dnsRecordCfTTLHelper',
];

test('Manage DNS is a visible sidebar route placed right after Certificates', () => {
    const src = read('../src/routers/modules/website.ts');
    const ssl = src.indexOf("path: '/websites/ssl',");
    const dns = src.indexOf("path: '/websites/dns-record',");
    const next = src.indexOf("path: '/websites/ssl/ca',");
    assert.ok(ssl >= 0 && dns > ssl && next > dns, 'dns-record route must follow the SSL route');
    const block = src.slice(dns, next);
    assert.ok(!block.includes('hidden: true'), 'dns-record route must not be hidden');
    assert.match(block, /title: 'menu\.dnsRecord'/);
    assert.match(block, /permission: 'website_cert_view'/);
});

test('Certificates page no longer carries the Manage DNS button', () => {
    const src = read('../src/views/website/ssl/index.vue');
    assert.ok(!src.includes('openDnsRecord'));
    assert.ok(!src.includes('dnsRecordManage'));
});

test('every language defines the Manage DNS strings', () => {
    const dir = new URL('../src/lang/modules/', import.meta.url);
    for (const file of readdirSync(dir).filter((f) => f.endsWith('.ts'))) {
        const src = readFileSync(new URL(file, dir), 'utf8');
        assert.match(src, /^ {8}dnsRecord: '/m, `${file}: menu.dnsRecord`);
        for (const key of DNS_KEYS) {
            assert.match(src, new RegExp(`^ {8}${key}:\\s*['"]`, 'm'), `${file}: website.${key}`);
        }
        const helper = src.match(/^ {8}dnsRecordHostHelper:\s*(['"])(.+)\1,/m)[2];
        const i18n = createI18n({ legacy: false, locale: 'test', messages: { test: { helper } } });
        assert.equal(i18n.global.t('helper'), helper.replace("{'@'}", '@'), file);
    }
});

test('Manage DNS is registered in the backend sidebar menu', () => {
    const entry = /Label: "SSL-DNS-RECORD", Path: "\/websites\/dns-record"/;
    assert.match(read('../../core/init/migration/helper/menu.go'), entry);
    assert.match(read('../../core/init/migration/migrate.go'), /migrations\.AddDnsRecordMenu/);
});

test('Use IP skips loopback node addresses and asks for the detected address on demand', () => {
    const src = read('../src/views/website/ssl/dns-record/create/index.vue');
    assert.match(src, /let ip = res\.data\.systemIP;/);
    assert.match(src, /currentNodeAddr\.value && !isLoopbackAddr\(currentNodeAddr\.value\)/);
    assert.match(src, /getDetectedSystemIP\(\)/);
    assert.match(src, /!checkIp\(value\) && value\.startsWith\('127\.'\)/, 'the whole 127/8 range is loopback');
    assert.match(src, /!checkIp\(ip\)/);
    assert.match(src, /!checkIpV6\(ip\)/);
});

test('Use IP warns when the filled address is private', () => {
    const src = read('../src/views/website/ssl/dns-record/create/index.vue');
    assert.match(src, /isPrivateIPAddress\(ip\)/);
    assert.match(src, /website\.dnsRecordUseIPPrivate/);
});

test('private and reserved address ranges are recognized', () => {
    for (const addr of [
        '10.0.0.1',
        '172.16.0.1',
        '172.31.255.254',
        '192.168.1.10',
        '127.0.0.1',
        '169.254.1.1',
        '100.64.0.1',
        '::1',
        'fd00::1',
        'fe80::1',
        '::ffff:192.168.1.1',
    ]) {
        assert.equal(isPrivateIPAddress(addr), true, addr);
    }
    for (const addr of ['1.2.3.4', '8.8.8.8', '172.32.0.1', '2400:3200::1', '']) {
        assert.equal(isPrivateIPAddress(addr), false, addr);
    }
});
