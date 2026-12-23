import { CompressType } from '@/enums/files';
import i18n from '@/lang';

export const Mimetypes = new Map([
    ['application/zip', CompressType.Zip],
    ['application/x-zip', CompressType.Zip],
    ['application/x-zip-compressed', CompressType.Zip],
    ['application/x-tar', CompressType.Tar],
    ['application/x-bzip2', CompressType.Bz2],
    ['application/gzip', CompressType.TarGz],
    ['application/x-gzip', CompressType.TarGz],
    ['application/x-gunzip', CompressType.TarGz],
    ['application/gzipped', CompressType.TarGz],
    ['application/gzip-compressed', CompressType.TarGz],
    ['application/x-gzip-compressed', CompressType.TarGz],
    ['gzip/document', CompressType.TarGz],
    ['application/x-xz', CompressType.Xz],
    ['application/octet-stream', CompressType.Tar],
    ['application/x-rar-compressed', CompressType.Rar],
    ['application/vnd.rar', CompressType.Rar],
    ['application/rar', CompressType.Rar],
    ['application/x-7z-compressed', CompressType['7z']],
]);

export const Languages = [
    {
        label: 'plaintext',
        value: ['txt'],
    },
    {
        label: 'json',
        value: ['json'],
    },
    {
        label: 'vue',
        value: ['vue'],
    },
    {
        label: 'typescript',
        value: ['ts'],
    },
    {
        label: 'lua',
        value: ['lua'],
    },
    {
        label: 'markdown',
        value: ['md'],
    },
    {
        label: 'dockerfile',
        value: ['dockerfile'],
    },
    {
        label: 'yaml',
        value: ['yml', 'yaml'],
    },
    {
        label: 'xml',
        value: ['xml'],
    },
    {
        label: 'php',
        value: ['php'],
    },
    {
        label: 'sql',
        value: ['sql'],
    },
    {
        label: 'go',
        value: ['go'],
    },
    {
        label: 'html',
        value: ['html'],
    },
    {
        label: 'javascript',
        value: ['js'],
    },
    {
        label: 'java',
        value: ['java'],
    },
    {
        label: 'kotlin',
        value: ['kt'],
    },
    {
        label: 'python',
        value: ['py'],
    },
    {
        label: 'redis',
        value: ['redis'],
    },
    {
        label: 'shell',
        value: ['sh'],
    },
    {
        label: 'css',
        value: ['css'],
    },
    {
        label: 'ini',
        value: ['ini'],
    },
];

export const Rewrites = [
    'default',
    'wordpress',
    'wp2',
    'typecho',
    'typecho2',
    'thinkphp',
    'yii2',
    'laravel5',
    'discuz',
    'discuzx',
    'discuzx2',
    'discuzx3',
    'EduSoho',
    'EmpireCMS',
    'ShopWind',
    'crmeb',
    'dabr',
    'dbshop',
    'dedecms',
    'drupal',
    'ecshop',
    'emlog',
    'maccms',
    'mvc',
    'niushop',
    'pbootcms',
    'phpcms',
    'sablog',
    'seacms',
    'shopex',
    'zblog',
];

export const Units = [
    { label: i18n.global.t('commons.units.second'), value: 's' },
    { label: i18n.global.t('commons.units.minute'), value: 'm' },
    { label: i18n.global.t('commons.units.hour'), value: 'h' },
    { label: i18n.global.t('commons.units.day'), value: 'd' },
    { label: i18n.global.t('commons.units.week'), value: 'w' },
    { label: i18n.global.t('commons.units.month'), value: 'M' },
    { label: i18n.global.t('commons.units.year'), value: 'y' },
];

export const sizeUnits = [
    { label: 'B', value: 'b' },
    { label: 'KB', value: 'k' },
    { label: 'MB', value: 'm' },
    { label: 'GB', value: 'g' },
];

export const AcmeAccountTypes = [
    { label: "Let's Encrypt", value: 'letsencrypt' },
    { label: 'ZeroSSL', value: 'zerossl' },
    { label: 'Buypass', value: 'buypass' },
    { label: 'Google Cloud', value: 'google' },
    { label: i18n.global.t('ssl.customAcme'), value: 'custom' },
];

export const KeyTypes = [
    { label: 'EC 256', value: 'EC256' },
    { label: 'EC 384', value: 'EC384' },
    { label: 'RSA 2048', value: 'RSA2048' },
    { label: 'RSA 3072', value: 'RSA3072' },
    { label: 'RSA 4096', value: 'RSA4096' },
];

export const DNSTypes = [
    {
        label: i18n.global.t('website.aliyun'),
        value: 'AliYun',
    },
    {
        label: i18n.global.t('website.aliEsa'),
        value: 'AliESA',
    },
    {
        label: i18n.global.t('website.awsRoute53'),
        value: 'AWSRoute53',
    },
    {
        label: i18n.global.t('website.tencentCloud'),
        value: 'TencentCloud',
    },
    {
        label: i18n.global.t('website.huaweicloud'),
        value: 'HuaweiCloud',
    },
    {
        label: 'Hurricane Electric (dns.he.net)',
        value: 'Hurricane',
    },
    {
        label: 'GoDaddy',
        value: 'Godaddy',
    },
    {
        label: 'Cloudflare',
        value: 'CloudFlare',
    },
    {
        label: 'Vercel',
        value: 'Vercel',
    },
    {
        label: 'CloudDNS',
        value: 'CloudDns',
    },
    {
        label: 'NameSilo',
        value: 'NameSilo',
    },
    {
        label: 'Netcup',
        value: 'Netcup',
    },
    {
        label: 'NameCheap',
        value: 'NameCheap',
    },
    {
        label: 'Name.com',
        value: 'NameCom',
    },
    {
        label: 'Dynu',
        value: 'Dynu',
    },
    {
        label: 'reg.ru',
        value: 'RegRu',
    },
    {
        label: 'FreeMyIP',
        value: 'FreeMyIP',
    },
    {
        label: i18n.global.t('ssl.baiduCloud'),
        value: 'BaiduCloud',
    },
    {
        label: i18n.global.t('website.rainyun'),
        value: 'RainYun',
    },
    {
        label: i18n.global.t('website.westCN'),
        value: 'WestCN',
    },
    {
        label: 'ClouDNS',
        value: 'ClouDNS',
    },
    {
        label: 'Spaceship',
        value: 'Spaceship',
    },
    {
        label: 'OVH',
        value: 'Ovh',
    },
    {
        label: 'Acme DNS',
        value: 'AcmeDNS',
    },
    {
        label: i18n.global.t('website.volcengine'),
        value: 'Volcengine',
    },
    {
        label: 'PorkBun',
        value: 'PorkBun',
    },
    {
        label: 'DNSPod',
        value: 'DnsPod',
        deprecated: true,
    },
    {
        label: 'Dynadot',
        value: 'Dynadot',
    },
    {
        label: 'Technitium',
        value: 'Technitium',
    },
    {
        label: 'Ionos',
        value: 'Ionos',
    },
    {
        label: 'Ionos Cloud',
        value: 'IonosCloud',
    },
];

export const Fields = [
    {
        label: 'URL',
        value: 'URL',
    },
    {
        label: 'IP',
        value: 'IP',
    },
    {
        label: 'Header',
        value: 'Header',
    },
    {
        label: 'Host',
        value: 'Host',
    },
    {
        label: i18n.global.t('xpack.waf.method'),
        value: 'Method',
    },
];

export const Patterns = [
    {
        label: i18n.global.t('xpack.waf.contain'),
        value: 'contain',
        hidden: ['Method'],
    },
    {
        label: i18n.global.t('xpack.waf.notContain'),
        value: 'notContain',
        hidden: ['Method'],
    },
    {
        label: i18n.global.t('xpack.waf.equal'),
        value: 'eq',
    },
    {
        label: i18n.global.t('xpack.waf.notEqual'),
        value: 'notEq',
    },
    {
        label: i18n.global.t('xpack.waf.regex'),
        value: 'regex',
        hidden: ['Method'],
    },
    {
        label: i18n.global.t('xpack.waf.belongToIpGroup'),
        value: 'belongToIpGroup',
    },
    {
        label: i18n.global.t('xpack.waf.notBelongToIpGroup'),
        value: 'notBelongToIpGroup',
    },
];

export const HttpCodes = [
    {
        label: i18n.global.t('xpack.waf.badReq'),
        value: 400,
    },
    {
        label: i18n.global.t('xpack.waf.forbidden'),
        value: 403,
    },
    {
        label: i18n.global.t('xpack.waf.notFound'),
        value: 404,
    },
    {
        label: i18n.global.t('xpack.waf.noRes'),
        value: 444,
    },
    {
        label: i18n.global.t('xpack.waf.serverErr'),
        value: 500,
    },
    {
        label: i18n.global.t('xpack.waf.serviceUnavailable'),
        value: 503,
    },
    {
        label: i18n.global.t('xpack.waf.gatewayTimeout'),
        value: 504,
    },
];

export const HttpMethods = [
    {
        label: 'GET',
        value: 'GET',
    },
    {
        label: 'POST',
        value: 'POST',
    },
    {
        label: 'PUT',
        value: 'PUT',
    },
    {
        label: 'DELETE',
        value: 'DELETE',
    },
    {
        label: 'HEAD',
        value: 'HEAD',
    },
    {
        label: 'OPTIONS',
        value: 'OPTIONS',
    },
    {
        label: 'PATCH',
        value: 'PATCH',
    },
    {
        label: 'TRACE',
        value: 'TRACE',
    },
];

export const Actions = [
    {
        label: i18n.global.t('xpack.waf.actionAllow'),
        value: 'allow',
    },
    {
        label: i18n.global.t('xpack.waf.deny'),
        value: 'deny',
    },
    {
        label: i18n.global.t('xpack.waf.captcha'),
        value: 'captcha',
    },
    {
        label: i18n.global.t('xpack.waf.fiveSeconds'),
        value: 'five_seconds',
    },
];

export const getAlgorithms = (type: string) => {
    const baseAlgorithms = [
        {
            label: i18n.global.t('commons.table.default'),
            value: 'default',
            placeHolder: i18n.global.t('website.defaultHelper'),
        },
        {
            label: i18n.global.t('website.ipHash'),
            value: 'ip_hash',
            placeHolder: i18n.global.t('website.ipHashHelper'),
        },
        {
            label: i18n.global.t('website.leastConn'),
            value: 'least_conn',
            placeHolder: i18n.global.t('website.leastConnHelper'),
        },
    ];

    if (type === 'stream') {
        return baseAlgorithms.filter((algo) => algo.value !== 'ip_hash');
    }

    return baseAlgorithms;
};

export const getStatusStrategy = () => [
    {
        label: i18n.global.t('website.strategyDown'),
        value: 'down',
    },
    {
        label: i18n.global.t('website.strategyBackup'),
        value: 'backup',
    },
];

export const getWebsiteTypes = () => [
    {
        label: i18n.global.t('website.deployment'),
        value: 'deployment',
    },
    {
        label: i18n.global.t('runtime.runtime'),
        value: 'runtime',
    },
    {
        label: i18n.global.t('website.static'),
        value: 'static',
    },
    {
        label: i18n.global.t('website.proxy'),
        value: 'proxy',
    },
    {
        label: i18n.global.t('website.subsite'),
        value: 'subsite',
    },
    {
        label: i18n.global.t('website.stream'),
        value: 'stream',
    },
];
