'use strict';
'require view';
'require fs';
'require ui';
'require uci';
'require rpc';
'require poll';

var CTL = '/usr/libexec/tomato-tunnel/ctl';
var CONF = 'tomato-tunnel';
var TG = 'https://t.me/dudulrealnofek';
var THANKS = [
	[ 'wegare', 'https://github.com/wegare123/stl', 'stl' ],
	[ 'heiher', 'https://github.com/heiher/hev-socks5-tunnel', 'hev-socks5-tunnel' ],
	[ 'David Fifield', 'https://www.bamsoftware.com/software/dnstt/', 'dnstt' ],
	[ 'apernet', 'https://github.com/apernet/hysteria', 'Hysteria' ],
	[ 'XTLS', 'https://github.com/XTLS/Xray-core', 'Xray-core' ],
	[ 'Zephyruso', 'https://github.com/Zephyruso/zashboard', 'Zashboard' ],
	[ 'Go team', 'https://pkg.go.dev/golang.org/x/crypto/ssh', 'x/crypto/ssh' ],
	[ 'OpenWrt & ImmortalWrt', 'https://openwrt.org/', 'OpenWrt' ],
	[ 'ePro Dev. Team', null ]
];
var REPO = 'dudul19/luci-app-tomato-tunnel';

(function() {
	if (!ui || !ui.addNotification || ui.addNotification.__tomatoAuto) return;
	var orig = ui.addNotification.bind(ui);
	function wrapped() {
		var node = orig.apply(null, arguments);
		var cls = Array.prototype.slice.call(arguments, 2).join(' ');
		if (node && !/\b(warning|error|danger)\b/.test(cls)) {
			setTimeout(function() {
				try { if (node && node.parentNode) node.parentNode.removeChild(node); } catch (e) {}
			}, 5000);
		}
		return node;
	}
	wrapped.__tomatoAuto = true;
	ui.addNotification = wrapped;
})();

var callCommit = rpc.declare({ object: 'uci', method: 'commit', params: [ 'config' ] });
var callGetOpt = rpc.declare({ object: 'uci', method: 'get', params: [ 'config', 'section', 'option' ], expect: { value: null } });

function isDenied(e) { return !!e && (e.code === -32002 || e.name === 'PermissionError' || /access denied|permission denied/i.test(String(e.message || e))); }
function sessionAlive() {
	return fs.exec(CTL, [ 'version' ]).then(function() { return true; }, function(e) { return !isDenied(e); });
}
function commitWait(conf) {
	var deadline = Date.now() + 100000, told = false;
	function attempt() {
		return callCommit(conf).catch(function(e) {
			if (!isDenied(e)) throw e;
			return sessionAlive().then(function(alive) {
				if (!alive) throw new Error('Your LuCI login has expired. Log in again, then press Save once more.');
				if (Date.now() > deadline) throw new Error('Another LuCI change is still waiting for "Apply" confirmation. Confirm or revert it (top right of LuCI), then press Save again.');
				if (!told) { told = true; ui.addNotification(null, E('p', 'Another LuCI change is still being applied. Saving as soon as it is confirmed or rolled back…'), 'info'); }
				return new Promise(function(r) { setTimeout(r, 3000); }).then(attempt);
			});
		});
	}
	return attempt();
}
function applyLocked() {
	return callCommit(CONF).then(function() { return false; }, function(e) {
		if (!isDenied(e)) return false;
		return sessionAlive();
	});
}
function pendingOps(conf) {
	var s = uci.state;
	if (!s || !s.creates || !s.changes || !s.deletes) return null;
	var out = [], n = s.creates[conf] || {}, c = s.changes[conf] || {}, d = s.deletes[conf] || {};
	function val(sid, o, v) {
		if (v == null) out.push('del', sid, o, '');
		else if (Array.isArray(v)) { out.push('list', sid, o, ''); v.forEach(function(x) { out.push('addlist', sid, o, String(x)); }); }
		else out.push('set', sid, o, String(v));
	}
	Object.keys(d).forEach(function(sid) {
		if (d[sid] === true) out.push('del', sid, '', '');
		else Object.keys(d[sid]).forEach(function(o) { out.push('del', sid, o, ''); });
	});
	Object.keys(n).sort(function(a, b) { return (n[a]['.index'] || 0) - (n[b]['.index'] || 0); }).forEach(function(sid) {
		var x = n[sid];
		out.push(x['.anonymous'] || !x['.create'] ? 'add' : 'sec', sid, x['.type'], '');
		Object.keys(x).forEach(function(k) { if (k.charAt(0) !== '.') val(sid, k, x[k]); });
	});
	Object.keys(c).forEach(function(sid) {
		if (d[sid] === true || n[sid]) return;
		Object.keys(c[sid]).forEach(function(o) { val(sid, o, c[sid][o]); });
	});
	if (s.reorder && s.reorder[conf]) uci.sections(conf).forEach(function(x, i) { out.push('order', x['.name'], '', String(i)); });
	return out;
}
function saveDirect() {
	var ops = pendingOps(CONF);
	if (!ops) return uci.save().then(function() { return commitWait(CONF); });
	var run = ops.length ? fs.exec(CTL, [ 'uci-ops' ].concat(ops)) : Promise.resolve({ code: 0 });
	return run.then(function(r) {
		if (r.code !== 0) throw new Error(((r.stdout || '') + (r.stderr || '')).trim() || 'could not write the settings');
		uci.unload(CONF);
		ui.addNotification(null, E('p', 'Saved. Another LuCI change is still waiting for "Apply" confirmation (top right of LuCI); Tomato Tunnel saved without it.'), 'info');
	});
}

var PRESETS = [
	[ '', 'SSH Direct', 0, 0, 0, 0 ],
	[ 'p', 'SSH + Payload', 1, 0, 0, 0 ],
	[ 'pe', 'SSH + Payload + Enhanced', 1, 0, 1, 0 ],
	[ 't', 'SSH + TLS (SNI)', 0, 1, 0, 0 ],
	[ 'pt', 'SSH + Payload + TLS', 1, 1, 0, 0 ],
	[ 'pte', 'SSH + Payload + TLS + Enhanced', 1, 1, 1, 0 ],
	[ 'd', 'SSH + SlowDNS', 0, 0, 0, 1 ],
	[ 'pd', 'SSH + Payload + SlowDNS', 1, 0, 0, 1 ],
	[ 'ped', 'SSH + Payload + Enhanced + SlowDNS', 1, 0, 1, 1 ]
];
function layers(p) {
	var m = p.mode || '';
	var L = { payload: m === 'payload' || m === 'ws' || m === 'wss', tls: m === 'ssl' || m === 'wss', dns: m === 'dns' };
	if (p.use_payload != null) L.payload = p.use_payload === '1';
	if (p.use_tls != null) L.tls = p.use_tls === '1';
	if (p.use_slowdns != null) L.dns = p.use_slowdns === '1';
	L.enh = L.payload && p.enhanced === '1';
	L.zivpn = p.type === 'zivpn';
	L.xray = p.type === 'xray';
	if (L.zivpn || L.xray) { L.payload = L.tls = L.enh = false; L.dns = L.xray && p.use_slowdns === '1'; }
	L.insecure = p.insecure !== '0';
	return L;
}
var XPROTO = [ [ 'vless', 'VLESS' ], [ 'vmess', 'VMess' ], [ 'trojan', 'Trojan' ] ];
var XNET = [ [ 'tcp', 'TCP' ], [ 'ws', 'WebSocket' ], [ 'httpupgrade', 'HTTPUpgrade' ], [ 'grpc', 'gRPC' ], [ 'xhttp', 'XHTTP' ] ];
var XSEC = [ [ 'none', 'None' ], [ 'tls', 'TLS' ] ];
var XNETS = { tcp: 'TCP', ws: 'WS', httpupgrade: 'HTTPUpgrade', grpc: 'gRPC', xhttp: 'XHTTP' };
function xd(p) {
	var x = { proto: p.x_proto || 'vless', net: p.x_net || 'tcp', sec: p.x_sec || 'none' };
	x.dns = p.use_slowdns === '1';
	if (x.dns) { x.sec = 'none'; if (x.net === 'tcp' || x.net === 'grpc') x.net = 'ws'; }
	x.payOK = !x.dns && (x.net === 'tcp' || x.net === 'ws' || x.net === 'httpupgrade');
	x.pay = x.payOK && p.use_payload === '1';
	x.enh = x.pay && p.enhanced === '1';
	return x;
}
function xrayLabel(p) {
	var x = xd(p), n = { vless: 'VLESS', vmess: 'VMess', trojan: 'Trojan' }[x.proto];
	return n + ' ' + XNETS[x.net] + (x.sec === 'tls' ? ' TLS' : (x.sec === 'reality' ? ' REALITY' : '')) + (x.dns ? ' + SlowDNS' : '') + (x.pay ? ' + Payload' + (x.enh ? ' + Enhanced' : '') : '');
}
function qs(q) {
	var o = {};
	String(q || '').split('&').forEach(function(kv) {
		if (!kv) return;
		var i = kv.indexOf('='), k = i < 0 ? kv : kv.slice(0, i), v = i < 0 ? '' : kv.slice(i + 1);
		try { o[decodeURIComponent(k)] = decodeURIComponent(v.replace(/\+/g, ' ')); } catch (e) { o[k] = v; }
	});
	return o;
}
function parseXrayLink(link) {
	link = String(link || '').trim();
	var m = link.match(/^(vless|trojan|vmess):\/\/(.+)$/i);
	if (!m) return null;
	var proto = m[1].toLowerCase(), rest = m[2], o = { type: 'xray', x_proto: proto };
	if (proto === 'vmess' && !/@/.test(rest.split('#')[0])) {
		var j;
		try { j = JSON.parse(b64dec(rest.split('#')[0].trim())); } catch (e) { return null; }
		var vnet = String(j.net || 'tcp').toLowerCase();
		if (vnet === 'raw') vnet = 'tcp';
		if (vnet === 'splithttp') vnet = 'xhttp';
		o.name = j.ps || j.add; o.host = j.add; o.port = String(j.port || 443); o.uuid = j.id;
		o.x_net = XNETS[vnet] ? vnet : 'tcp';
		o.x_sec = j.tls === 'tls' ? 'tls' : 'none';
		if (o.x_net === 'grpc') o.x_service = j.path || '';
		else if (j.path) o.x_path = j.path;
		if (j.host) o.x_host = j.host;
		if (j.sni) o.sni = j.sni;
		o.insecure = '1';
		return o;
	}
	var hash = '', i = rest.indexOf('#');
	if (i >= 0) { hash = rest.slice(i + 1); rest = rest.slice(0, i); }
	var q = '';
	i = rest.indexOf('?');
	if (i >= 0) { q = rest.slice(i + 1); rest = rest.slice(0, i); }
	rest = rest.replace(/\/$/, '');
	var at = rest.lastIndexOf('@');
	if (at < 0) return null;
	var cred = rest.slice(0, at), hp = rest.slice(at + 1);
	try { cred = decodeURIComponent(cred); } catch (e) {}
	var hm = hp.match(/^\[([^\]]+)\](?::(\d+))?$/) || hp.match(/^([^:]+)(?::(\d+))?$/);
	if (!hm) return null;
	var a = qs(q);
	var net = String(a.type || 'tcp').toLowerCase();
	if (net === 'raw') net = 'tcp';
	if (net === 'splithttp') net = 'xhttp';
	o.host = hm[1]; o.port = hm[2] || '443';
	if (proto === 'trojan') o.pass = cred; else o.uuid = cred;
	o.x_net = XNETS[net] ? net : 'tcp';
	if (a.security === 'reality') return { reality: true };
	o.x_sec = a.security === 'tls' ? 'tls' : (proto === 'trojan' && a.security !== 'none' ? 'tls' : 'none');
	if (a.path) o.x_path = a.path;
	if (a.host) o.x_host = a.host;
	if (a.serviceName) o.x_service = a.serviceName;
	if (a.mode && /^(auto|packet-up|stream-up|stream-one)$/.test(a.mode)) o.x_mode = a.mode;
	if (a.sni || a.peer) o.sni = a.sni || a.peer;
	if (a.pcs) o.pcs = a.pcs;
	if (a.vcn) o.vcn = a.vcn;
	o.insecure = (a.allowInsecure === '0' || a.insecure === '0') ? '0' : '1';
	try { hash = decodeURIComponent(hash); } catch (e) {}
	o.name = hash || o.host;
	return o;
}
function layerLabel(L) {
	if (L.zivpn) return 'ZiVPN';
	if (L.xray) return 'Xray';
	if (!L.payload && !L.tls && !L.dns) return 'SSH Direct';
	return 'SSH' + (L.payload ? ' + Payload' : '') + (L.tls ? ' + TLS' : '') + (L.enh ? ' + Enhanced' : '') + (L.dns ? ' + SlowDNS' : '');
}
function defPort(L) { return L.xray ? '443' : (L.zivpn ? '5667' : (L.tls ? '443' : (L.payload ? '80' : '22'))); }
var TEMPLATES = {
	ws: 'GET / HTTP/1.1[crlf]Host: [bug][crlf]Connection: Upgrade[crlf]User-Agent: [ua][crlf]Upgrade: websocket[crlf][crlf]',
	wss: 'GET wss://[bug]/ HTTP/1.1[crlf]Host: [bug][crlf]Connection: Upgrade[crlf]User-Agent: [ua][crlf]Upgrade: websocket[crlf][crlf]',
	connect: 'CONNECT [host_port] HTTP/1.1[crlf]Host: [bug][crlf][crlf]',
	enhanced: 'HEAD / HTTP/1.1[crlf]Host: [bug][crlf][crlf]PATCH / HTTP/1.1[crlf]Host: [host][crlf]Upgrade: websocket[crlf][crlf][split]HTTP/1.1[crlf][crlf]'
};
var XTEMPLATES = {
	plain: 'GET / HTTP/1.1[crlf]Host: [bug][crlf]Connection: Keep-Alive[crlf]User-Agent: [ua][crlf][crlf]',
	connect: 'CONNECT [host_port] HTTP/1.1[crlf]Host: [bug][crlf][crlf]',
	enhanced: 'HEAD / HTTP/1.1[crlf]Host: [bug][crlf][crlf][split]PATCH / HTTP/1.1[crlf]Host: [bug][crlf]Upgrade: websocket[crlf][crlf]'
};
var UAS = [
	[ 'Dalvik/2.1.0 (Linux; U; Android 13)', 'Android (Dalvik)' ],
	[ 'Mozilla/5.0 (Linux; Android 13; Mobile) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Mobile Safari/537.36', 'Chrome mobile' ]
];
var BOLT = '<svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><path d="M13 2 4 14h7l-1 8 9-12h-7z" fill="currentColor"/></svg>';
var TABS = [ [ 'dashboard', 'Dashboard' ], [ 'accounts', 'Accounts' ], [ 'usage', 'Usage' ], [ 'settings', 'Settings' ], [ 'log', 'Log' ] ];
function kindOf(d) {
	var L = layers(d);
	if (L.zivpn) return 'zv';
	if (L.xray) return 'xray';
	if (L.dns && !L.payload && !L.tls) return 'dns';
	if (L.tls && !L.payload && !L.dns) return 'ssl';
	if (L.payload && !L.dns && !L.enh && !d.proxy && (!d.payload || d.payload === TEMPLATES.ws || d.payload === TEMPLATES.wss)) return 'ws';
	return 'custom';
}
function kindKey(d) {
	var k = kindOf(d);
	if (k === 'xray') { var x = (d.x_proto || 'vless').toLowerCase(); return [ 'vless', 'vmess', 'trojan' ].indexOf(x) >= 0 ? x : 'vless'; }
	return k === 'zv' ? 'zivpn' : k === 'dns' ? 'slowdns' : 'ssh';
}
function niceLabel(d) {
	var k = kindOf(d), L = layers(d);
	if (k === 'ws') return L.tls ? 'SSH WebSocket + TLS' : 'SSH WebSocket';
	if (k === 'ssl') return 'SSH SSL / SNI';
	if (k === 'dns') return 'SSH SlowDNS';
	if (k === 'zv') return 'ZiVPN (UDP)';
	if (k === 'xray') return 'Xray · ' + xrayLabel(d);
	return layerLabel(L);
}
var RESTART_KEYS = [ 'api_enabled', 'api_listen', 'api_port', 'api_secret', 'net_mode', 'socks_port', 'socks_listen', 'wan_iface', 'dns_mode', 'dns_server', 'manage_dnsmasq', 'bypass', 'bypass_id', 'router_self', 'block_ads', 'direct_domain', 'rules', 'rules_default', 'rules_block', 'rule', 'ssh_compat', 'check_url', 'unified_delay', 'block_quic', 'tailscale', 'check_interval', 'check_fail', 'sessions', 'log_level' ];
var PROFILE_KEYS = [ 'name', 'type', 'use_payload', 'use_tls', 'use_slowdns', 'enhanced', 'insecure', 'host', 'port', 'user', 'pass', 'bug', 'ua', 'payload', 'proxy', 'udpgw', 'split_delay', 'dns_domain', 'dns_resolver', 'dns_pubkey', 'dns_type', 'dns_edns', 'dns_kcp_window', 'dns_polls', 'dns_sockets', 'dns_rto_max', 'dns_early_resend', 'expires', 'dashboard', 'wan', 'balance', 'balance_weight',
	'x_proto', 'uuid', 'x_net', 'x_path', 'x_host', 'x_service', 'x_mode', 'x_flow', 'x_sec', 'sni', 'fp', 'pbk', 'sid', 'spx', 'vcn', 'pcs', 'x_paypos' ];
function onDash(p) { return p.dashboard !== '0'; }
function inBal(p) { return p.balance !== '0'; }
var L3 = {};
function ifLabel(i) {
	var d = L3[i['.name']] || (i.device && i.device.charAt(0) !== '/' ? i.device : '') || i.proto || '';
	return i['.name'] + (d ? ' (' + d + ')' : '');
}
function wanOptions(cur) {
	var o = [ [ '', 'Auto (system route, mwan3 if used)' ] ];
	(uci.sections('network', 'interface') || []).forEach(function(i) {
		if (i['.name'] === 'loopback' || i['.name'] === 'lan' || /^tt|^tomato/.test(i['.name'])) return;
		o.push([ i['.name'], ifLabel(i) ]);
	});
	if (cur && !o.some(function(x) { return x[0] === cur; })) o.push([ cur, cur ]);
	return o;
}
var MON = [ 'Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec' ];

function parseExp(v) {
	var m = String(v || '').match(/^(\d{4})-(\d\d)-(\d\d)(?:[ T](\d\d):(\d\d))?/);
	if (!m) return null;
	return m[4] != null ? new Date(+m[1], +m[2] - 1, +m[3], +m[4], +m[5]) : new Date(+m[1], +m[2] - 1, +m[3], 23, 59, 59);
}
function dm(d) { return d.getDate() + ' ' + MON[d.getMonth()]; }
function expInfo(p, warn) {
	var t = parseExp(p.expires);
	if (t && t < new Date()) return { text: 'Expired ' + dm(t), cls: 'tt-exp bad', expired: true };
	if (!t) return null;
	var days = Math.floor((t - new Date()) / 86400000);
	if (days <= warn) return { text: days < 1 ? 'Expires today' : (days === 1 ? '1 day left' : days + ' days left'), cls: 'tt-exp warn', soon: true, days: days, at: t };
	return { text: 'Expires ' + dm(t) + ' · ' + days + ' days', cls: 'tt-exp' };
}
function firstPort(s) { var m = String(s || '').match(/\d+/); return m ? m[0] : ''; }
function b64enc(s) { return btoa(unescape(encodeURIComponent(s))); }
function b64dec(s) { return decodeURIComponent(escape(atob(s.replace(/-/g, '+').replace(/_/g, '/')))); }
function smooth(pts) {
	if (pts.length < 2) return '';
	var d = 'M' + pts[0][0].toFixed(1) + ',' + pts[0][1].toFixed(1);
	var low = Math.max.apply(null, pts.map(function(q) { return q[1]; }));
	for (var i = 0; i < pts.length - 1; i++) {
		var p0 = pts[i - 1] || pts[i], p1 = pts[i], p2 = pts[i + 1], p3 = pts[i + 2] || p2;
		var c1x = p1[0] + (p2[0] - p0[0]) / 6, c1y = Math.min(low, p1[1] + (p2[1] - p0[1]) / 6);
		var c2x = p2[0] - (p3[0] - p1[0]) / 6, c2y = Math.min(low, p2[1] - (p3[1] - p1[1]) / 6);
		d += ' C' + c1x.toFixed(1) + ',' + c1y.toFixed(1) + ' ' + c2x.toFixed(1) + ',' + c2y.toFixed(1) + ' ' + p2[0].toFixed(1) + ',' + p2[1].toFixed(1);
	}
	return d;
}

var NY_SVG = '<svg viewBox="0 0 1072 180" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><defs><radialGradient id="tt_nyf_sp" cx=".71" cy=".5" r=".42"><stop offset="0" stop-color="#4b2f93" stop-opacity=".95"/><stop offset=".55" stop-color="#2a1d5a" stop-opacity=".55"/><stop offset="1" stop-color="#10161c" stop-opacity="0"/></radialGradient><radialGradient id="tt_nyf_bl" cx=".97" cy=".2" r=".35"><stop offset="0" stop-color="#3a9fe8" stop-opacity=".45"/><stop offset="1" stop-color="#3a9fe8" stop-opacity="0"/></radialGradient><radialGradient id="tt_nyf_bl2" cx=".38" cy="1" r=".3"><stop offset="0" stop-color="#3a9fe8" stop-opacity=".22"/><stop offset="1" stop-color="#3a9fe8" stop-opacity="0"/></radialGradient></defs><rect width="1072" height="180" fill="#10161c"/><rect width="1072" height="180" fill="url(#tt_nyf_sp)"/><rect width="1072" height="180" fill="url(#tt_nyf_bl)"/><rect width="1072" height="180" fill="url(#tt_nyf_bl2)"/><circle cx="347" cy="119" r="0.6" fill="#e9d5ff" opacity="0.67"/><circle cx="935" cy="100" r="0.8" fill="#e9d5ff" opacity="0.45"/><circle cx="612" cy="93" r="1.2" fill="#e9d5ff" opacity="0.37"/><circle cx="751" cy="114" r="0.8" fill="#e9d5ff" opacity="0.52"/><circle cx="606" cy="88" r="0.8" fill="#e9d5ff" opacity="0.57"/><circle cx="625" cy="138" r="1" fill="#e9d5ff" opacity="0.39"/><circle cx="987" cy="118" r="1" fill="#e9d5ff" opacity="0.76"/><circle cx="420" cy="74" r="1" fill="#e9d5ff" opacity="0.72"/><circle cx="1059" cy="67" r="0.6" fill="#e9d5ff" opacity="0.77"/><circle cx="651" cy="45" r="1" fill="#e9d5ff" opacity="0.65"/><circle cx="603" cy="135" r="0.6" fill="#e9d5ff" opacity="0.45"/><circle cx="728" cy="55" r="1.2" fill="#e9d5ff" opacity="0.63"/><circle cx="864" cy="88" r="0.6" fill="#e9d5ff" opacity="0.56"/><circle cx="550" cy="56" r="0.6" fill="#e9d5ff" opacity="0.72"/><circle cx="515" cy="128" r="0.8" fill="#e9d5ff" opacity="0.51"/><circle cx="1031" cy="66" r="1" fill="#e9d5ff" opacity="0.37"/><circle cx="904" cy="48" r="1.2" fill="#e9d5ff" opacity="0.41"/><circle cx="483" cy="136" r="0.6" fill="#e9d5ff" opacity="0.46"/><circle cx="740" cy="77" r="1" fill="#e9d5ff" opacity="0.37"/><circle cx="815" cy="67" r="0.6" fill="#e9d5ff" opacity="0.84"/><circle cx="1006" cy="110" r="1" fill="#e9d5ff" opacity="0.73"/><circle cx="903" cy="114" r="0.6" fill="#e9d5ff" opacity="0.76"/><circle cx="1003" cy="134" r="0.8" fill="#e9d5ff" opacity="0.64"/><circle cx="552" cy="78" r="1" fill="#e9d5ff" opacity="0.60"/><circle cx="751" cy="144" r="1.2" fill="#e9d5ff" opacity="0.49"/><circle cx="752" cy="112" r="1" fill="#e9d5ff" opacity="0.89"/><circle cx="377" cy="110" r="0.6" fill="#e9d5ff" opacity="0.86"/><circle cx="424" cy="37" r="1" fill="#e9d5ff" opacity="0.82"/><circle cx="1022" cy="99" r="0.6" fill="#e9d5ff" opacity="0.79"/><circle cx="732" cy="102" r="0.8" fill="#e9d5ff" opacity="0.71"/><circle cx="742" cy="139" r="0.6" fill="#e9d5ff" opacity="0.42"/><circle cx="654" cy="73" r="0.6" fill="#e9d5ff" opacity="0.63"/><circle cx="542" cy="100" r="0.6" fill="#e9d5ff" opacity="0.76"/><circle cx="635" cy="41" r="0.6" fill="#e9d5ff" opacity="0.63"/><circle cx="351" cy="94" r="1" fill="#e9d5ff" opacity="0.37"/><circle cx="814" cy="127" r="0.8" fill="#e9d5ff" opacity="0.75"/><circle cx="748" cy="131" r="1" fill="#e9d5ff" opacity="0.87"/><circle cx="912" cy="117" r="1.2" fill="#e9d5ff" opacity="0.56"/><circle cx="498" cy="56" r="0.8" fill="#e9d5ff" opacity="0.36"/><circle cx="916" cy="98" r="0.6" fill="#e9d5ff" opacity="0.37"/><circle cx="329" cy="40" r="1.2" fill="#e9d5ff" opacity="0.71"/><circle cx="1069" cy="37" r="1" fill="#e9d5ff" opacity="0.41"/><circle cx="905" cy="118" r="1.2" fill="#e9d5ff" opacity="0.87"/><circle cx="433" cy="70" r="1.2" fill="#e9d5ff" opacity="0.58"/><circle cx="449" cy="141" r="1" fill="#e9d5ff" opacity="0.41"/><circle cx="458" cy="120" r="0.8" fill="#e9d5ff" opacity="0.42"/><circle cx="904" cy="65" r="1" fill="#e9d5ff" opacity="0.61"/><circle cx="1022" cy="56" r="1.2" fill="#e9d5ff" opacity="0.81"/><circle cx="984" cy="94" r="1.2" fill="#e9d5ff" opacity="0.67"/><circle cx="1066" cy="79" r="0.6" fill="#e9d5ff" opacity="0.73"/><circle cx="341" cy="107" r="0.8" fill="#e9d5ff" opacity="0.81"/><circle cx="1040" cy="50" r="1" fill="#e9d5ff" opacity="0.40"/><circle cx="624" cy="97" r="1.2" fill="#e9d5ff" opacity="0.59"/><circle cx="895" cy="136" r="1.2" fill="#e9d5ff" opacity="0.85"/><circle cx="512" cy="51" r="1.2" fill="#e9d5ff" opacity="0.83"/><circle cx="381" cy="101" r="1" fill="#e9d5ff" opacity="0.50"/><circle cx="330" cy="134" r="1.2" fill="#e9d5ff" opacity="0.39"/><circle cx="681" cy="72" r="1.2" fill="#e9d5ff" opacity="0.45"/><circle cx="588" cy="130" r="1.2" fill="#e9d5ff" opacity="0.47"/><circle cx="722" cy="104" r="0.6" fill="#e9d5ff" opacity="0.67"/><circle cx="554" cy="128" r="1" fill="#e9d5ff" opacity="0.50"/><circle cx="529" cy="40" r="1" fill="#e9d5ff" opacity="0.33"/><circle cx="971" cy="115" r="0.8" fill="#e9d5ff" opacity="0.35"/><circle cx="618" cy="62" r="0.8" fill="#e9d5ff" opacity="0.44"/><circle cx="506" cy="59" r="1" fill="#e9d5ff" opacity="0.60"/><circle cx="339" cy="59" r="1.2" fill="#e9d5ff" opacity="0.42"/><circle cx="422" cy="140" r="0.8" fill="#e9d5ff" opacity="0.76"/><circle cx="928" cy="68" r="1" fill="#e9d5ff" opacity="0.36"/><circle cx="361" cy="73" r="1.2" fill="#e9d5ff" opacity="0.85"/><circle cx="332" cy="109" r="0.6" fill="#e9d5ff" opacity="0.63"/><path d="M640 52 Q640 62 650 62 Q640 62 640 72 Q640 62 630 62 Q640 62 640 52 Z" fill="#ffd6f3" opacity=".9"/><path d="M905 104 Q905 112 913 112 Q905 112 905 120 Q905 112 897 112 Q905 112 905 104 Z" fill="#3a9fe8" opacity=".9"/><path d="M560 85.0 Q560 92 567.0 92 Q560 92 560 99.0 Q560 92 553.0 92 Q560 92 560 85.0 Z" fill="#ffd6f3" opacity=".9"/><path d="M880 50 Q880 56 886 56 Q880 56 880 62 Q880 56 874 56 Q880 56 880 50 Z" fill="#ffffff" opacity=".9"/></svg>';
var NY_MID = '<svg class="tt-nyt" viewBox="0 0 170 80" aria-label="Happy New Year 2027" role="img"><defs><radialGradient id="tt_nyf_t" cx=".36" cy=".32" r=".75"><stop offset="0" stop-color="#ff8a75"/><stop offset=".5" stop-color="#e11d2e"/><stop offset="1" stop-color="#7f0d17"/></radialGradient><filter id="tt_nyf_gl" x="-30%" y="-60%" width="160%" height="220%"><feGaussianBlur in="SourceAlpha" stdDeviation="2.6" result="b"/><feFlood flood-color="#ff55d4" flood-opacity=".9"/><feComposite in2="b" operator="in" result="g"/><feMerge><feMergeNode in="g"/><feMergeNode in="g"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs><text filter="url(#tt_nyf_gl)" x="85" y="20" fill="#ffd6f3" font-family="Nunito,Inter,Segoe UI,Roboto,Helvetica,Arial,sans-serif" font-weight="900" font-size="12" letter-spacing="2.5" text-anchor="middle">HAPPY NEW YEAR</text><text x="56" y="72" fill="#ffd6f3" font-family="Nunito,Inter,Segoe UI,Roboto,Helvetica,Arial,sans-serif" font-weight="900" font-size="42" text-anchor="end" filter="url(#tt_nyf_gl)">2</text><ellipse cx="76.3" cy="56.9" rx="16.8" ry="15.5" fill="url(#tt_nyf_t)"/><path d="M76.3 42.3 l-7.0 -1.9 l4.7 3.1 l-0.8 -5.4 l3.1 4.7 l3.1 -4.7 l-0.8 5.4 l4.7 -3.1 Z" fill="#22a447"/><circle cx="71.2" cy="56.1" r="1.4" fill="#3b0a0f"/><circle cx="81.4" cy="56.1" r="1.4" fill="#3b0a0f"/><path d="M73.2 60.0 q3.1 2.8 6.2 0" stroke="#3b0a0f" stroke-width="1.1" fill="none" stroke-linecap="round"/><text x="97" y="72" fill="#ffd6f3" font-family="Nunito,Inter,Segoe UI,Roboto,Helvetica,Arial,sans-serif" font-weight="900" font-size="42" text-anchor="start" filter="url(#tt_nyf_gl)">2<tspan fill="#3a9fe8">7</tspan></text></svg>';
var XMAS_SVG = '<svg viewBox="0 0 1072 180" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><defs><linearGradient id="tt_xs" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#06142b"/><stop offset=".55" stop-color="#0c2f4a"/><stop offset="1" stop-color="#11524f"/></linearGradient><linearGradient id="tt_xg" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#16304a"/><stop offset=".42" stop-color="#2c4f70"/><stop offset=".6" stop-color="#dbe7f5"/><stop offset="1" stop-color="#eef4fb"/></linearGradient><radialGradient id="tt_xw" cx=".5" cy=".5" r=".5"><stop offset="0" stop-color="#fbbf24" stop-opacity=".45"/><stop offset="1" stop-color="#fbbf24" stop-opacity="0"/></radialGradient><radialGradient id="tt_xt" cx=".36" cy=".32" r=".75"><stop offset="0" stop-color="#ff8a75"/><stop offset=".5" stop-color="#e11d2e"/><stop offset="1" stop-color="#7f0d17"/></radialGradient></defs><rect width="1072" height="180" fill="url(#tt_xs)"/><circle cx="782" cy="9" r="0.8" fill="#fff" opacity="0.5"/><circle cx="979" cy="13" r="1" fill="#fff" opacity="0.35"/><circle cx="636" cy="80" r="1" fill="#fff" opacity="0.35"/><circle cx="264" cy="81" r="1.2" fill="#fff" opacity="0.7"/><circle cx="413" cy="73" r="1.2" fill="#fff" opacity="0.5"/><circle cx="380" cy="78" r="1" fill="#fff" opacity="0.7"/><circle cx="971" cy="75" r="0.8" fill="#fff" opacity="0.7"/><circle cx="211" cy="84" r="1.2" fill="#fff" opacity="0.5"/><circle cx="858" cy="53" r="0.8" fill="#fff" opacity="0.7"/><circle cx="339" cy="87" r="1" fill="#fff" opacity="0.35"/><circle cx="154" cy="59" r="1.2" fill="#fff" opacity="0.35"/><circle cx="270" cy="13" r="1.2" fill="#fff" opacity="0.35"/><circle cx="168" cy="82" r="0.8" fill="#fff" opacity="0.5"/><circle cx="925" cy="63" r="1" fill="#fff" opacity="0.7"/><circle cx="1043" cy="91" r="1" fill="#fff" opacity="0.5"/><circle cx="127" cy="71" r="1" fill="#fff" opacity="0.35"/><circle cx="107" cy="60" r="1" fill="#fff" opacity="0.7"/><circle cx="946" cy="10" r="1" fill="#fff" opacity="0.35"/><circle cx="889" cy="87" r="1.2" fill="#fff" opacity="0.5"/><circle cx="141" cy="24" r="0.8" fill="#fff" opacity="0.35"/><circle cx="489" cy="95" r="0.8" fill="#fff" opacity="0.7"/><circle cx="286" cy="36" r="0.8" fill="#fff" opacity="0.5"/><circle cx="441" cy="29" r="1.2" fill="#fff" opacity="0.7"/><circle cx="935" cy="55" r="1" fill="#fff" opacity="0.5"/><circle cx="1023" cy="71" r="1" fill="#fff" opacity="0.5"/><circle cx="874" cy="65" r="1" fill="#fff" opacity="0.5"/><circle cx="612" cy="86" r="13" fill="#fef3c7"/><circle cx="618" cy="81" r="11.5" fill="#0b2944"/><circle cx="800" cy="98" r="90" fill="url(#tt_xw)"/><g transform="translate(0 -14)"><path d="M0 132 Q140 112 300 126 T620 118 T900 122 T1072 112 L1072 180 L0 180 Z" fill="#1d4061" opacity=".8"/><path d="M548 98 L560.6 128 L535.4 128 Z" fill="#0b3a2c"/><path d="M548 98 L551.528 106.4 L548 104.6 L544.472 106.4 Z" fill="#e8f0fa"/><path d="M572 88 L588.8 128 L555.2 128 Z" fill="#0b3a2c"/><path d="M572 88 L576.704 99.2 L572 96.8 L567.296 99.2 Z" fill="#e8f0fa"/><path d="M-20 44 Q47.0 66 114 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><path d="M114 44 Q181.0 66 248 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><path d="M248 44 Q315.0 66 382 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><path d="M382 44 Q449.0 66 516 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><path d="M516 44 Q583.0 66 650 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><path d="M650 44 Q717.0 66 784 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><path d="M784 44 Q851.0 66 918 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><path d="M918 44 Q985.0 66 1052 44" stroke="#0f3d2a" stroke-width="2.2" fill="none"/><circle cx="7" cy="54.0" r="5" fill="#ef4444" opacity=".25"/><ellipse cx="7" cy="54.0" rx="2.2" ry="3" fill="#ef4444"/><circle cx="47" cy="58.0" r="5" fill="#fbbf24" opacity=".25"/><ellipse cx="47" cy="58.0" rx="2.2" ry="3" fill="#fbbf24"/><circle cx="87" cy="54.0" r="5" fill="#22c55e" opacity=".25"/><ellipse cx="87" cy="54.0" rx="2.2" ry="3" fill="#22c55e"/><circle cx="141" cy="54.0" r="5" fill="#60a5fa" opacity=".25"/><ellipse cx="141" cy="54.0" rx="2.2" ry="3" fill="#60a5fa"/><circle cx="181" cy="58.0" r="5" fill="#f472b6" opacity=".25"/><ellipse cx="181" cy="58.0" rx="2.2" ry="3" fill="#f472b6"/><circle cx="221" cy="54.0" r="5" fill="#ef4444" opacity=".25"/><ellipse cx="221" cy="54.0" rx="2.2" ry="3" fill="#ef4444"/><circle cx="275" cy="54.0" r="5" fill="#fbbf24" opacity=".25"/><ellipse cx="275" cy="54.0" rx="2.2" ry="3" fill="#fbbf24"/><circle cx="315" cy="58.0" r="5" fill="#22c55e" opacity=".25"/><ellipse cx="315" cy="58.0" rx="2.2" ry="3" fill="#22c55e"/><circle cx="355" cy="54.0" r="5" fill="#60a5fa" opacity=".25"/><ellipse cx="355" cy="54.0" rx="2.2" ry="3" fill="#60a5fa"/><circle cx="409" cy="54.0" r="5" fill="#f472b6" opacity=".25"/><ellipse cx="409" cy="54.0" rx="2.2" ry="3" fill="#f472b6"/><circle cx="449" cy="58.0" r="5" fill="#ef4444" opacity=".25"/><ellipse cx="449" cy="58.0" rx="2.2" ry="3" fill="#ef4444"/><circle cx="489" cy="54.0" r="5" fill="#fbbf24" opacity=".25"/><ellipse cx="489" cy="54.0" rx="2.2" ry="3" fill="#fbbf24"/><circle cx="543" cy="54.0" r="5" fill="#22c55e" opacity=".25"/><ellipse cx="543" cy="54.0" rx="2.2" ry="3" fill="#22c55e"/><circle cx="583" cy="58.0" r="5" fill="#60a5fa" opacity=".25"/><ellipse cx="583" cy="58.0" rx="2.2" ry="3" fill="#60a5fa"/><circle cx="623" cy="54.0" r="5" fill="#f472b6" opacity=".25"/><ellipse cx="623" cy="54.0" rx="2.2" ry="3" fill="#f472b6"/><circle cx="677" cy="54.0" r="5" fill="#ef4444" opacity=".25"/><ellipse cx="677" cy="54.0" rx="2.2" ry="3" fill="#ef4444"/><circle cx="717" cy="58.0" r="5" fill="#fbbf24" opacity=".25"/><ellipse cx="717" cy="58.0" rx="2.2" ry="3" fill="#fbbf24"/><circle cx="757" cy="54.0" r="5" fill="#22c55e" opacity=".25"/><ellipse cx="757" cy="54.0" rx="2.2" ry="3" fill="#22c55e"/><circle cx="811" cy="54.0" r="5" fill="#60a5fa" opacity=".25"/><ellipse cx="811" cy="54.0" rx="2.2" ry="3" fill="#60a5fa"/><circle cx="851" cy="58.0" r="5" fill="#f472b6" opacity=".25"/><ellipse cx="851" cy="58.0" rx="2.2" ry="3" fill="#f472b6"/><circle cx="891" cy="54.0" r="5" fill="#ef4444" opacity=".25"/><ellipse cx="891" cy="54.0" rx="2.2" ry="3" fill="#ef4444"/><circle cx="945" cy="54.0" r="5" fill="#fbbf24" opacity=".25"/><ellipse cx="945" cy="54.0" rx="2.2" ry="3" fill="#fbbf24"/><circle cx="985" cy="58.0" r="5" fill="#22c55e" opacity=".25"/><ellipse cx="985" cy="58.0" rx="2.2" ry="3" fill="#22c55e"/><circle cx="1025" cy="54.0" r="5" fill="#60a5fa" opacity=".25"/><ellipse cx="1025" cy="54.0" rx="2.2" ry="3" fill="#60a5fa"/><path d="M0 180 L0 136 Q160 124 330 134 T680 128 T1072 126 L1072 180 Z" fill="url(#tt_xg)"/><path d="M0 180 L0 152 Q300 142 560 148 T1072 144 L1072 180 Z" fill="#9fb6d4" opacity=".35"/><g transform="translate(800 130) scale(.8) translate(-800 -130)"><path d="M800 90 L835.0 130 L765.0 130 Z" fill="#14532d"/><path d="M769.0 128 Q800 122 831.0 128" stroke="#fde68a" stroke-width="1.3" fill="none" opacity=".8"/><path d="M800 70 L828.0 110 L772.0 110 Z" fill="#166534"/><path d="M776.0 108 Q800 102 824.0 108" stroke="#fde68a" stroke-width="1.3" fill="none" opacity=".8"/><path d="M800 54 L821.0 92 L779.0 92 Z" fill="#15803d"/><path d="M783.0 90 Q800 84 817.0 90" stroke="#fde68a" stroke-width="1.3" fill="none" opacity=".8"/><rect x="794" y="130" width="12" height="8" fill="#5b3a1e"/><circle cx="785" cy="122" r="2.6" fill="#ef4444"/><circle cx="812" cy="118" r="2.6" fill="#fbbf24"/><circle cx="798" cy="104" r="2.6" fill="#60a5fa"/><circle cx="790" cy="92" r="2.6" fill="#ef4444"/><circle cx="808" cy="96" r="2.6" fill="#fbbf24"/><circle cx="800" cy="80" r="2.6" fill="#f472b6"/><circle cx="820" cy="126" r="2.6" fill="#60a5fa"/><circle cx="778" cy="112" r="2.6" fill="#fbbf24"/><circle cx="800" cy="60" r="12" fill="#fde68a" opacity=".25"/><path d="M800.0 52.0 L802.0 57.2 L807.6 57.5 L803.2 61.1 L804.7 66.5 L800.0 63.4 L795.3 66.5 L796.8 61.1 L792.4 57.5 L798.0 57.2 Z" fill="#fde68a"/></g><rect x="842" y="122" width="18" height="14" fill="#dc2626"/><rect x="849" y="122" width="4" height="14" fill="#fde68a"/><rect x="840" y="119" width="22" height="4" fill="#b91c1c"/><rect x="864" y="127" width="13" height="10" fill="#2563eb"/><rect x="869" y="127" width="3" height="10" fill="#f8fafc"/><rect x="752" y="126" width="14" height="11" fill="#16a34a"/><rect x="758" y="126" width="3" height="11" fill="#fde68a"/><ellipse cx="700" cy="136" rx="18" ry="3" fill="#0b2338" opacity=".25"/><circle cx="700" cy="121" r="16" fill="url(#tt_xt)"/><ellipse cx="694" cy="118" rx="3" ry="5" fill="#fff" opacity=".28" transform="rotate(-25 694 118)"/><circle cx="695" cy="122" r="1.6" fill="#3b0a0a"/><circle cx="705" cy="122" r="1.6" fill="#3b0a0a"/><path d="M697 127 Q700 129.5 703 127" stroke="#3b0a0a" stroke-width="1.3" fill="none" stroke-linecap="round"/><circle cx="691" cy="126" r="2.4" fill="#fda4af" opacity=".6"/><circle cx="709" cy="126" r="2.4" fill="#fda4af" opacity=".6"/><path d="M687 111 Q698 85 720 93 Q710 99 713 111 Z" fill="#dc2626"/><rect x="685" y="108" width="30" height="6" rx="3" fill="#f8fafc"/><circle cx="721" cy="93" r="3.6" fill="#f8fafc"/><path d="M685 112 q-6 -1 -9 3 q5 1 9 -1z" fill="#22c55e"/></g><circle cx="1028" cy="148" r="1" fill="#fff" opacity="0.6"/><circle cx="854" cy="70" r="1" fill="#fff" opacity="0.8"/><circle cx="470" cy="103" r="1" fill="#fff" opacity="0.45"/><circle cx="530" cy="95" r="1" fill="#fff" opacity="0.8"/><circle cx="532" cy="105" r="1" fill="#fff" opacity="0.45"/><circle cx="1063" cy="133" r="1.3" fill="#fff" opacity="0.8"/><circle cx="66" cy="64" r="1.3" fill="#fff" opacity="0.8"/><circle cx="652" cy="40" r="1" fill="#fff" opacity="0.6"/><circle cx="317" cy="99" r="1.6" fill="#fff" opacity="0.45"/><circle cx="560" cy="41" r="1" fill="#fff" opacity="0.8"/><circle cx="444" cy="100" r="1.3" fill="#fff" opacity="0.45"/><circle cx="153" cy="108" r="1" fill="#fff" opacity="0.6"/><circle cx="340" cy="94" r="1.3" fill="#fff" opacity="0.6"/><circle cx="152" cy="121" r="1" fill="#fff" opacity="0.8"/><circle cx="251" cy="67" r="1" fill="#fff" opacity="0.6"/><circle cx="592" cy="131" r="1.6" fill="#fff" opacity="0.6"/><circle cx="519" cy="65" r="1" fill="#fff" opacity="0.45"/><circle cx="565" cy="139" r="2" fill="#fff" opacity="0.45"/><circle cx="1056" cy="69" r="1" fill="#fff" opacity="0.6"/><circle cx="140" cy="125" r="1.3" fill="#fff" opacity="0.6"/><circle cx="976" cy="37" r="1.3" fill="#fff" opacity="0.6"/><circle cx="921" cy="76" r="1" fill="#fff" opacity="0.6"/><circle cx="917" cy="70" r="1.6" fill="#fff" opacity="0.45"/><circle cx="737" cy="83" r="1" fill="#fff" opacity="0.45"/><circle cx="106" cy="113" r="1" fill="#fff" opacity="0.45"/><circle cx="805" cy="96" r="1" fill="#fff" opacity="0.45"/><circle cx="284" cy="115" r="1" fill="#fff" opacity="0.8"/><circle cx="642" cy="67" r="1" fill="#fff" opacity="0.45"/><circle cx="767" cy="43" r="1" fill="#fff" opacity="0.8"/><circle cx="66" cy="44" r="2" fill="#fff" opacity="0.45"/><circle cx="151" cy="132" r="1" fill="#fff" opacity="0.45"/><circle cx="135" cy="91" r="1.3" fill="#fff" opacity="0.6"/><circle cx="549" cy="125" r="1.3" fill="#fff" opacity="0.6"/><circle cx="750" cy="101" r="1" fill="#fff" opacity="0.45"/><circle cx="164" cy="69" r="1.3" fill="#fff" opacity="0.45"/><circle cx="155" cy="94" r="2" fill="#fff" opacity="0.45"/><circle cx="917" cy="38" r="1.3" fill="#fff" opacity="0.6"/><circle cx="371" cy="131" r="1.3" fill="#fff" opacity="0.8"/><circle cx="398" cy="66" r="2" fill="#fff" opacity="0.6"/><circle cx="412" cy="38" r="2" fill="#fff" opacity="0.6"/><circle cx="283" cy="69" r="1.3" fill="#fff" opacity="0.6"/><circle cx="362" cy="50" r="2" fill="#fff" opacity="0.45"/><circle cx="662" cy="92" r="1.3" fill="#fff" opacity="0.8"/><circle cx="428" cy="73" r="1.6" fill="#fff" opacity="0.6"/><circle cx="912" cy="76" r="1" fill="#fff" opacity="0.45"/><circle cx="705" cy="110" r="2" fill="#fff" opacity="0.8"/></svg>';
var BANNERS = [
	[ 'xmas', 'Christmas', XMAS_SVG ],
	[ 'tomato', 'Tomato', '<svg viewBox="0 0 1072 180" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><defs><linearGradient id="tt_tmb" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#3b0909"/><stop offset=".5" stop-color="#a51c1c"/><stop offset="1" stop-color="#f97316"/></linearGradient><radialGradient id="tt_tmf" cx=".36" cy=".32" r=".75"><stop offset="0" stop-color="#ff8a75"/><stop offset=".5" stop-color="#e11d2e"/><stop offset="1" stop-color="#7f0d17"/></radialGradient><pattern id="tt_tmd" width="22" height="22" patternUnits="userSpaceOnUse"><circle cx="2" cy="2" r="1.4" fill="#fff" opacity=".1"/></pattern></defs><rect width="1072" height="180" fill="url(#tt_tmb)"/><rect width="1072" height="180" fill="url(#tt_tmd)"/><circle cx="860" cy="112" r="140" fill="none" stroke="#fff" stroke-opacity=".07" stroke-width="18"/><circle cx="860" cy="112" r="190" fill="none" stroke="#fff" stroke-opacity=".05" stroke-width="14"/><circle cx="706" cy="150" r="26" fill="url(#tt_tmf)"/><ellipse cx="696" cy="140" rx="5.2" ry="8.8" fill="#fff" opacity=".3" transform="rotate(-25 696 140)"/><path d="M0 0 C3.3 -3.3 11.0 -2.8 16.5 0 C11.0 2.8 3.3 3.3 0 0Z" fill="#22c55e" transform="translate(706 127) rotate(-160)"/><path d="M0 0 C3.3 -3.3 11.0 -2.8 16.5 0 C11.0 2.8 3.3 3.3 0 0Z" fill="#16a34a" transform="translate(706 127) rotate(-20)"/><path d="M0 0 C3.3 -3.3 11.0 -2.8 16.5 0 C11.0 2.8 3.3 3.3 0 0Z" fill="#22c55e" transform="translate(706 127) rotate(35)"/><path d="M0 0 C3.3 -3.3 11.0 -2.8 16.5 0 C11.0 2.8 3.3 3.3 0 0Z" fill="#16a34a" transform="translate(706 127) rotate(92)"/><path d="M0 0 C3.3 -3.3 11.0 -2.8 16.5 0 C11.0 2.8 3.3 3.3 0 0Z" fill="#22c55e" transform="translate(706 127) rotate(145)"/><path d="M706 127 q1.1 -4.4 3.3 -7.7" stroke="#15803d" stroke-width="2.2" stroke-linecap="round" fill="none"/><circle cx="1004" cy="60" r="18" fill="url(#tt_tmf)"/><ellipse cx="997" cy="53" rx="3.6" ry="6.1" fill="#fff" opacity=".3" transform="rotate(-25 997 53)"/><path d="M0 0 C2.4 -2.4 8.0 -2.0 12.0 0 C8.0 2.0 2.4 2.4 0 0Z" fill="#22c55e" transform="translate(1004 44) rotate(-160)"/><path d="M0 0 C2.4 -2.4 8.0 -2.0 12.0 0 C8.0 2.0 2.4 2.4 0 0Z" fill="#16a34a" transform="translate(1004 44) rotate(-20)"/><path d="M0 0 C2.4 -2.4 8.0 -2.0 12.0 0 C8.0 2.0 2.4 2.4 0 0Z" fill="#22c55e" transform="translate(1004 44) rotate(35)"/><path d="M0 0 C2.4 -2.4 8.0 -2.0 12.0 0 C8.0 2.0 2.4 2.4 0 0Z" fill="#16a34a" transform="translate(1004 44) rotate(92)"/><path d="M0 0 C2.4 -2.4 8.0 -2.0 12.0 0 C8.0 2.0 2.4 2.4 0 0Z" fill="#22c55e" transform="translate(1004 44) rotate(145)"/><path d="M1004 44 q0.8 -3.2 2.4 -5.6" stroke="#15803d" stroke-width="1.6" stroke-linecap="round" fill="none"/><circle cx="612" cy="46" r="10" fill="url(#tt_tmf)"/><ellipse cx="608" cy="42" rx="2.0" ry="3.4" fill="#fff" opacity=".3" transform="rotate(-25 608 42)"/><path d="M0 0 C1.5 -1.5 5.0 -1.2 7.5 0 C5.0 1.2 1.5 1.5 0 0Z" fill="#22c55e" transform="translate(612 37) rotate(-160)"/><path d="M0 0 C1.5 -1.5 5.0 -1.2 7.5 0 C5.0 1.2 1.5 1.5 0 0Z" fill="#16a34a" transform="translate(612 37) rotate(-20)"/><path d="M0 0 C1.5 -1.5 5.0 -1.2 7.5 0 C5.0 1.2 1.5 1.5 0 0Z" fill="#22c55e" transform="translate(612 37) rotate(35)"/><path d="M0 0 C1.5 -1.5 5.0 -1.2 7.5 0 C5.0 1.2 1.5 1.5 0 0Z" fill="#16a34a" transform="translate(612 37) rotate(92)"/><path d="M0 0 C1.5 -1.5 5.0 -1.2 7.5 0 C5.0 1.2 1.5 1.5 0 0Z" fill="#22c55e" transform="translate(612 37) rotate(145)"/><path d="M612 37 q0.5 -2.0 1.5 -3.5" stroke="#15803d" stroke-width="1.0" stroke-linecap="round" fill="none"/><g transform="translate(816.5 39) scale(.34)"><ellipse cx="128" cy="150" rx="100" ry="88" fill="#ec185d"/><path fill="#2fb36d" d="M128 48L135.6 62.7L166 61.8L140.4 70L151.5 84.2L128 74.5L104.5 84.2L115.6 70L90 61.8L120.4 62.7Z"/><rect x="123" y="38" width="10" height="26" rx="5" fill="#2fb36d"/><path d="M80 120L116 150L80 180" fill="none" stroke="#fff" stroke-width="20"/><rect x="130" y="166" width="44" height="18" fill="#fff"/></g></svg>' ],
	[ 'night', 'Night Sky', '<svg viewBox="0 0 1072 180" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><defs><linearGradient id="tt_ng" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#020617"/><stop offset=".6" stop-color="#1e1b4b"/><stop offset="1" stop-color="#3b2f7a"/></linearGradient><mask id="tt_nm"><rect width="1072" height="180" fill="#fff"/><circle cx="898" cy="48" r="30" fill="#000"/></mask></defs><rect width="1072" height="180" fill="url(#tt_ng)"/><circle cx="60" cy="30" r="1.2" fill="#fff" opacity="0.80"/><circle cx="180" cy="60" r="1.0" fill="#fff" opacity="0.60"/><circle cx="300" cy="22" r="1.5" fill="#fff" opacity="0.90"/><circle cx="420" cy="70" r="1.0" fill="#fff" opacity="0.50"/><circle cx="520" cy="30" r="1.3" fill="#fff" opacity="0.80"/><circle cx="610" cy="90" r="1.0" fill="#fff" opacity="0.50"/><circle cx="700" cy="20" r="1.6" fill="#fff" opacity="0.90"/><circle cx="760" cy="64" r="1.0" fill="#fff" opacity="0.60"/><circle cx="980" cy="90" r="1.2" fill="#fff" opacity="0.70"/><circle cx="1040" cy="30" r="1.0" fill="#fff" opacity="0.60"/><circle cx="380" cy="110" r="1.0" fill="#fff" opacity="0.40"/><circle cx="150" cy="120" r="1.0" fill="#fff" opacity="0.40"/><circle cx="880" cy="58" r="34" fill="#fef3c7" mask="url(#tt_nm)"/><circle cx="880" cy="58" r="52" fill="#fef3c7" opacity=".06"/><path d="M0 180 L0 140 L120 96 L220 130 L330 84 L450 128 L560 100 L680 140 L800 104 L930 136 L1072 98 L1072 180 Z" fill="#141033"/><path d="M0 180 L0 160 L160 130 L300 158 L470 126 L620 160 L780 134 L940 162 L1072 140 L1072 180 Z" fill="#0b0920"/></svg>' ],
	[ 'forest', 'Forest', '<svg viewBox="0 0 1072 180" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><defs><linearGradient id="tt_fg" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#052e16"/><stop offset=".6" stop-color="#166534"/><stop offset="1" stop-color="#65a30d"/></linearGradient></defs><rect width="1072" height="180" fill="url(#tt_fg)"/><circle cx="900" cy="70" r="44" fill="#fde68a" opacity=".9"/><path d="M0 180 L0 120 Q200 70 420 118 T820 104 T1072 96 L1072 180 Z" fill="#14532d" opacity=".9"/><path d="M0 180 L0 146 Q260 110 520 146 T1072 132 L1072 180 Z" fill="#052e16"/><path d="M560 150 l14 -40 l14 40 z" fill="#022c16"/><path d="M600 150 l14 -40 l14 40 z" fill="#022c16"/><path d="M640 150 l14 -40 l14 40 z" fill="#022c16"/><path d="M980 150 l14 -40 l14 40 z" fill="#022c16"/><path d="M1020 150 l14 -40 l14 40 z" fill="#022c16"/></svg>' ],
	[ 'ocean', 'Ocean', '<svg viewBox="0 0 1072 180" preserveAspectRatio="xMidYMid slice" aria-hidden="true"><defs><linearGradient id="tt_og" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#082f49"/><stop offset=".55" stop-color="#0369a1"/><stop offset="1" stop-color="#38bdf8"/></linearGradient></defs><rect width="1072" height="180" fill="url(#tt_og)"/><circle cx="880" cy="64" r="40" fill="#fef9c3" opacity=".95"/><path d="M0 120 Q90 100 180 120 T360 120 T540 120 T720 120 T900 120 T1080 120 L1072 180 L0 180 Z" fill="#fff" opacity=".12"/><path d="M0 140 Q90 122 180 140 T360 140 T540 140 T720 140 T900 140 T1080 140 L1072 180 L0 180 Z" fill="#fff" opacity=".18"/><path d="M0 160 Q90 146 180 160 T360 160 T540 160 T720 160 T900 160 T1080 160 L1072 180 L0 180 Z" fill="#082f49" opacity=".6"/></svg>' ],
	[ 'newyear', 'Happy New Year', NY_SVG ]
];
var WM_BANNER = '<svg class="tt-wm" viewBox="26 12 370 222" role="img" aria-label="Tomato Tunnel"><path fill="#ffffff" d="M55.2 118Q47.8 118 43.6 113.8Q39.4 109.6 39.4 102.2V81.5H26.4V69.6H39.4V56H52.6V69.6H71.5V81.5H52.6V101.7Q52.6 103.7 53.6 104.9Q54.6 106.1 56.6 106.1H71.1V118ZM103.2 118.9Q96.8 118.9 92 116.5Q87.3 114 84.7 109.7Q82.1 105.3 82.1 99.5V88.1Q82.1 82.3 84.7 77.9Q87.3 73.6 92 71.1Q96.8 68.7 103.2 68.7Q109.7 68.7 114.4 71.1Q119.1 73.6 121.7 77.9Q124.3 82.3 124.3 88.1V99.5Q124.3 105.3 121.7 109.7Q119.1 114 114.4 116.5Q109.7 118.9 103.2 118.9ZM103.2 107.4Q107.1 107.4 109.1 105.4Q111.1 103.3 111.1 99.5V88.1Q111.1 84.2 109.1 82.2Q107.1 80.2 103.2 80.2Q99.4 80.2 97.3 82.2Q95.3 84.2 95.3 88.1V99.5Q95.3 103.3 97.3 105.4Q99.4 107.4 103.2 107.4ZM132.9 118V69.6H143.8V77.1H143.9Q144.2 73.4 146.4 71.1Q148.6 68.7 152 68.7Q155.2 68.7 157.5 71Q159.9 73.2 160.6 76.8Q160.8 73.1 163.1 70.9Q165.4 68.7 168.8 68.7Q173.2 68.7 176.1 72.2Q179.1 75.6 179.1 81V118H167.7V82.5Q167.7 78.3 164.4 78.3Q161.2 78.3 161.2 82.5V118H150.8V82.5Q150.8 78.3 147.6 78.3Q144.3 78.3 144.3 82.5V118ZM202.6 118.9Q195.3 118.9 191.1 114.7Q186.9 110.5 186.9 103.7Q186.9 96.4 192.1 92.2Q197.3 88 206.7 88H216.2V84.9Q216.2 82.2 214.3 80.6Q212.4 79.1 208.9 79.1Q205.5 79.1 203.6 80.4Q201.6 81.7 201.4 84.3H188.9Q189.2 77.2 194.5 72.9Q199.9 68.7 209.1 68.7Q218.7 68.7 224 73.1Q229.4 77.5 229.4 85.4V118H216.6V109.6Q215.8 114 212 116.4Q208.3 118.9 202.6 118.9ZM207.2 108.3Q211.4 108.3 213.8 106.3Q216.2 104.2 216.2 100.8V95.9H207Q203.4 95.9 201.5 97.6Q199.6 99.3 199.6 102.1Q199.6 104.8 201.6 106.6Q203.6 108.3 207.2 108.3ZM266.4 118Q259 118 254.8 113.8Q250.6 109.6 250.6 102.2V81.5H237.6V69.6H250.6V56H263.8V69.6H282.7V81.5H263.8V101.7Q263.8 103.7 264.8 104.9Q265.8 106.1 267.8 106.1H282.3V118Z"/><path fill="#ff6b98" d="M314.4 118.9Q308 118.9 303.2 116.5Q298.5 114 295.9 109.7Q293.3 105.3 293.3 99.5V88.1Q293.3 82.3 295.9 77.9Q298.5 73.6 303.2 71.1Q308 68.7 314.4 68.7Q320.9 68.7 325.6 71.1Q330.3 73.6 332.9 77.9Q335.5 82.3 335.5 88.1V99.5Q335.5 105.3 332.9 109.7Q330.3 114 325.6 116.5Q320.9 118.9 314.4 118.9ZM314.4 107.4Q318.3 107.4 320.3 105.4Q322.3 103.3 322.3 99.5V88.1Q322.3 84.2 320.3 82.2Q318.3 80.2 314.4 80.2Q310.6 80.2 308.5 82.2Q306.5 84.2 306.5 88.1V99.5Q306.5 103.3 308.5 105.4Q310.6 107.4 314.4 107.4Z"/><path fill="#fde68a" d="M55.2 214Q47.8 214 43.6 209.8Q39.4 205.6 39.4 198.2V177.5H26.4V165.6H39.4V152H52.6V165.6H71.5V177.5H52.6V197.7Q52.6 199.7 53.6 200.9Q54.6 202.1 56.6 202.1H71.1V214ZM103.2 214.9Q93.4 214.9 87.9 209.6Q82.4 204.3 82.4 195.2V165.6H95.6V195.1Q95.6 203.4 103.2 203.4Q106.8 203.4 108.8 201.3Q110.8 199.1 110.8 195.1V165.6H124V195.2Q124 204.4 118.4 209.6Q112.9 214.9 103.2 214.9ZM135.4 214V165.6H148.2V174.4Q149.2 170 152.7 167.4Q156.2 164.7 161.2 164.7Q168.2 164.7 172.5 169.6Q176.8 174.6 176.8 182.8V214H163.6V184.1Q163.6 180.3 161.6 178.2Q159.6 176.2 156.1 176.2Q152.6 176.2 150.6 178.2Q148.6 180.3 148.6 184.1V214ZM188.2 214V165.6H201V174.4Q202 170 205.5 167.4Q209 164.7 214 164.7Q221 164.7 225.3 169.6Q229.6 174.6 229.6 182.8V214H216.4V184.1Q216.4 180.3 214.4 178.2Q212.4 176.2 208.9 176.2Q205.4 176.2 203.4 178.2Q201.4 180.3 201.4 184.1V214ZM261.7 214.9Q255.3 214.9 250.5 212.5Q245.7 210 243.1 205.7Q240.5 201.3 240.5 195.5V184.1Q240.5 178.3 243.1 173.9Q245.7 169.6 250.5 167.1Q255.3 164.7 261.7 164.7Q268.1 164.7 272.8 167.1Q277.5 169.6 280.1 173.9Q282.7 178.3 282.7 184.1V193.1H253.1V195.5Q253.1 200.1 255.2 202.2Q257.4 204.3 261.7 204.3Q264.5 204.3 266.6 203.4Q268.7 202.6 269.1 200.8H282Q280.6 207.1 275.1 211Q269.5 214.9 261.7 214.9ZM253.1 184.1V185.2L270.1 185V183.9Q270.1 179.4 268.1 177Q266 174.5 261.7 174.5Q257.4 174.5 255.2 177Q253.1 179.6 253.1 184.1ZM322.8 214Q317.7 214 313.8 211.8Q309.9 209.7 307.8 205.8Q305.6 201.9 305.6 196.8V161.6H290.2V149.8H318.8V196.4Q318.8 199 320.3 200.5Q321.7 202.1 324.1 202.1H337.7V214Z"/><path fill="#2fb36d" transform="translate(235 15.3) scale(.62)" d="M128 64C128 48 120 38 112 32L120 28C130 36 136 48 136 62Z M134 52C146 34 170 30 186 36C176 54 154 62 134 58Z"/><rect x="350.8" y="150" width="30" height="68" rx="3" fill="#fde68a"/></svg>';
var LOCKUP_THEME = '<svg class="tt-wm tt-lock" viewBox="12 20 600 222" role="img" aria-label="Tomato Tunnel"><g transform="translate(16 16) scale(.875)"><ellipse cx="128" cy="150" rx="100" ry="88" fill="#ec185d"/><path fill="#2fb36d" d="M128 48L135.6 62.7L166 61.8L140.4 70L151.5 84.2L128 74.5L104.5 84.2L115.6 70L90 61.8L120.4 62.7Z"/><rect x="123" y="38" width="10" height="26" rx="5" fill="#2fb36d"/><path d="M80 120L116 150L80 180" fill="none" stroke="#fff" stroke-width="20"/><rect x="130" y="166" width="44" height="18" fill="#fff"/></g><g transform="translate(236 0)"><path fill="currentColor" d="M55.2 118Q47.8 118 43.6 113.8Q39.4 109.6 39.4 102.2V81.5H26.4V69.6H39.4V56H52.6V69.6H71.5V81.5H52.6V101.7Q52.6 103.7 53.6 104.9Q54.6 106.1 56.6 106.1H71.1V118ZM103.2 118.9Q96.8 118.9 92 116.5Q87.3 114 84.7 109.7Q82.1 105.3 82.1 99.5V88.1Q82.1 82.3 84.7 77.9Q87.3 73.6 92 71.1Q96.8 68.7 103.2 68.7Q109.7 68.7 114.4 71.1Q119.1 73.6 121.7 77.9Q124.3 82.3 124.3 88.1V99.5Q124.3 105.3 121.7 109.7Q119.1 114 114.4 116.5Q109.7 118.9 103.2 118.9ZM103.2 107.4Q107.1 107.4 109.1 105.4Q111.1 103.3 111.1 99.5V88.1Q111.1 84.2 109.1 82.2Q107.1 80.2 103.2 80.2Q99.4 80.2 97.3 82.2Q95.3 84.2 95.3 88.1V99.5Q95.3 103.3 97.3 105.4Q99.4 107.4 103.2 107.4ZM132.9 118V69.6H143.8V77.1H143.9Q144.2 73.4 146.4 71.1Q148.6 68.7 152 68.7Q155.2 68.7 157.5 71Q159.9 73.2 160.6 76.8Q160.8 73.1 163.1 70.9Q165.4 68.7 168.8 68.7Q173.2 68.7 176.1 72.2Q179.1 75.6 179.1 81V118H167.7V82.5Q167.7 78.3 164.4 78.3Q161.2 78.3 161.2 82.5V118H150.8V82.5Q150.8 78.3 147.6 78.3Q144.3 78.3 144.3 82.5V118ZM202.6 118.9Q195.3 118.9 191.1 114.7Q186.9 110.5 186.9 103.7Q186.9 96.4 192.1 92.2Q197.3 88 206.7 88H216.2V84.9Q216.2 82.2 214.3 80.6Q212.4 79.1 208.9 79.1Q205.5 79.1 203.6 80.4Q201.6 81.7 201.4 84.3H188.9Q189.2 77.2 194.5 72.9Q199.9 68.7 209.1 68.7Q218.7 68.7 224 73.1Q229.4 77.5 229.4 85.4V118H216.6V109.6Q215.8 114 212 116.4Q208.3 118.9 202.6 118.9ZM207.2 108.3Q211.4 108.3 213.8 106.3Q216.2 104.2 216.2 100.8V95.9H207Q203.4 95.9 201.5 97.6Q199.6 99.3 199.6 102.1Q199.6 104.8 201.6 106.6Q203.6 108.3 207.2 108.3ZM266.4 118Q259 118 254.8 113.8Q250.6 109.6 250.6 102.2V81.5H237.6V69.6H250.6V56H263.8V69.6H282.7V81.5H263.8V101.7Q263.8 103.7 264.8 104.9Q265.8 106.1 267.8 106.1H282.3V118Z"/><path fill="#ec185d" d="M314.4 118.9Q308 118.9 303.2 116.5Q298.5 114 295.9 109.7Q293.3 105.3 293.3 99.5V88.1Q293.3 82.3 295.9 77.9Q298.5 73.6 303.2 71.1Q308 68.7 314.4 68.7Q320.9 68.7 325.6 71.1Q330.3 73.6 332.9 77.9Q335.5 82.3 335.5 88.1V99.5Q335.5 105.3 332.9 109.7Q330.3 114 325.6 116.5Q320.9 118.9 314.4 118.9ZM314.4 107.4Q318.3 107.4 320.3 105.4Q322.3 103.3 322.3 99.5V88.1Q322.3 84.2 320.3 82.2Q318.3 80.2 314.4 80.2Q310.6 80.2 308.5 82.2Q306.5 84.2 306.5 88.1V99.5Q306.5 103.3 308.5 105.4Q310.6 107.4 314.4 107.4Z"/><path fill="#7b6cc4" d="M55.2 214Q47.8 214 43.6 209.8Q39.4 205.6 39.4 198.2V177.5H26.4V165.6H39.4V152H52.6V165.6H71.5V177.5H52.6V197.7Q52.6 199.7 53.6 200.9Q54.6 202.1 56.6 202.1H71.1V214ZM103.2 214.9Q93.4 214.9 87.9 209.6Q82.4 204.3 82.4 195.2V165.6H95.6V195.1Q95.6 203.4 103.2 203.4Q106.8 203.4 108.8 201.3Q110.8 199.1 110.8 195.1V165.6H124V195.2Q124 204.4 118.4 209.6Q112.9 214.9 103.2 214.9ZM135.4 214V165.6H148.2V174.4Q149.2 170 152.7 167.4Q156.2 164.7 161.2 164.7Q168.2 164.7 172.5 169.6Q176.8 174.6 176.8 182.8V214H163.6V184.1Q163.6 180.3 161.6 178.2Q159.6 176.2 156.1 176.2Q152.6 176.2 150.6 178.2Q148.6 180.3 148.6 184.1V214ZM188.2 214V165.6H201V174.4Q202 170 205.5 167.4Q209 164.7 214 164.7Q221 164.7 225.3 169.6Q229.6 174.6 229.6 182.8V214H216.4V184.1Q216.4 180.3 214.4 178.2Q212.4 176.2 208.9 176.2Q205.4 176.2 203.4 178.2Q201.4 180.3 201.4 184.1V214ZM261.7 214.9Q255.3 214.9 250.5 212.5Q245.7 210 243.1 205.7Q240.5 201.3 240.5 195.5V184.1Q240.5 178.3 243.1 173.9Q245.7 169.6 250.5 167.1Q255.3 164.7 261.7 164.7Q268.1 164.7 272.8 167.1Q277.5 169.6 280.1 173.9Q282.7 178.3 282.7 184.1V193.1H253.1V195.5Q253.1 200.1 255.2 202.2Q257.4 204.3 261.7 204.3Q264.5 204.3 266.6 203.4Q268.7 202.6 269.1 200.8H282Q280.6 207.1 275.1 211Q269.5 214.9 261.7 214.9ZM253.1 184.1V185.2L270.1 185V183.9Q270.1 179.4 268.1 177Q266 174.5 261.7 174.5Q257.4 174.5 255.2 177Q253.1 179.6 253.1 184.1ZM322.8 214Q317.7 214 313.8 211.8Q309.9 209.7 307.8 205.8Q305.6 201.9 305.6 196.8V161.6H290.2V149.8H318.8V196.4Q318.8 199 320.3 200.5Q321.7 202.1 324.1 202.1H337.7V214Z"/><path fill="#2fb36d" transform="translate(235 15.3) scale(.62)" d="M128 64C128 48 120 38 112 32L120 28C130 36 136 48 136 62Z M134 52C146 34 170 30 186 36C176 54 154 62 134 58Z"/><rect x="350.8" y="150" width="30" height="68" rx="3" fill="#ec185d"/></g></svg>';
function bannerKey(k) { return { dusk: 'newyear', minimal: 'tomato' }[k] || k; }
function bannerSvg(k) { k = bannerKey(k); var b = BANNERS.filter(function(x) { return x[0] === k; })[0] || BANNERS[0]; return b[2]; }
function bannerMid(k) { return bannerKey(k) === 'newyear' ? NY_MID : ''; }

function raw(html) { var s = E('div', { 'style': 'display:contents' }); s.innerHTML = html; return s; }

function ctl(args) {
	return fs.exec(CTL, args).then(function(r) { return (r && r.stdout) || ''; }).catch(function() { return ''; });
}
function reloadConf() { uci.unload(CONF); return uci.load(CONF); }
function maskIP(ip) {
	var v4 = String(ip).split('.');
	if (v4.length === 4) return v4[0] + '.•••.•••.' + v4[3];
	var v6 = String(ip).split(':').filter(function(x) { return x; });
	return v6.length > 1 ? v6[0] + ':••••:' + v6[v6.length - 1] : '•••';
}
function ctlJSON(args) {
	return ctl(args).then(function(s) { try { return JSON.parse(s); } catch (e) { return {}; } });
}

function fmtBytes(n) {
	n = +n || 0;
	if (n < 1024) return n + ' B';
	var u = [ 'KB', 'MB', 'GB', 'TB' ], i = -1;
	do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
	return n.toFixed(n < 10 ? 2 : 1) + ' ' + u[i];
}
function fmtRate(bps) {
	var b = (+bps || 0) * 8;
	if (b < 1000) return b + ' bps';
	if (b < 1e6) return (b / 1e3).toFixed(0) + ' Kbps';
	return (b / 1e6).toFixed(1) + ' Mbps';
}
function fmtDur(sec) {
	sec = Math.max(0, sec | 0);
	var h = Math.floor(sec / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60;
	return (h < 10 ? '0' : '') + h + ':' + (m < 10 ? '0' : '') + m + ':' + (s < 10 ? '0' : '') + s;
}
function hhmm(ts) { var d = new Date(ts * 1000); return ('0' + d.getHours()).slice(-2) + ':' + ('0' + d.getMinutes()).slice(-2); }

var METHOD_NAMES = { 'none': 'Off', 'iface': 'Restart interface', 'at': 'Airplane mode (AT)', 'mm': 'ModemManager', 'hilink': 'HiLink / Orbit', 'adb': 'Android phone (ADB)' };
function ip4(s, fill) {
	var f = s.replace(/\.$/, '').split('.');
	if (!s || f.length > 4) return null;
	var out = [];
	for (var i = 0; i < 4; i++) {
		if (i >= f.length) { out.push(fill); continue; }
		if (!/^\d{1,3}$/.test(f[i]) || +f[i] > 255) return null;
		out.push(+f[i]);
	}
	return out;
}
function ipNum(a) { return ((a[0] * 256 + a[1]) * 256 + a[2]) * 256 + a[3]; }
function rangeMeans(from, to) {
	if (!from && !to) return [ true, '' ];
	if (!from) return [ false, 'Fill in "From"' ];
	if (to) {
		var a = ip4(from, 0), b = ip4(to, 255);
		if (!a || !b) return [ false, 'Not an IPv4 address' ];
		if (ipNum(b) < ipNum(a)) return [ false, '"To" is lower than "From"' ];
		return [ true, a.join('.') + ' – ' + b.join('.') ];
	}
	var m = /^([\d.]+)\/(\d{1,2})$/.exec(from);
	if (m) {
		var c = ip4(m[1], 0), n = +m[2];
		if (!c || n > 32) return [ false, 'Not a CIDR block' ];
		var size = Math.pow(2, 32 - n), lo = Math.floor(ipNum(c) / size) * size, hi = lo + size - 1;
		var dot = function(x) { return [ Math.floor(x / 16777216) % 256, Math.floor(x / 65536) % 256, Math.floor(x / 256) % 256, x % 256 ].join('.'); };
		return [ true, 'CIDR: ' + dot(lo) + ' – ' + dot(hi) ];
	}
	if (!/^[\d.:a-fA-F]+$/.test(from)) return [ false, 'Not an IP prefix' ];
	return [ true, 'Starts with ' + from ];
}
var uid = 0;
function trows(kids) {
	return E('div', { 'class': 'cbi-section tt-d' }, kids);
}
function trow(title, descr, left, right) {
	return E('div', { 'class': 'tt-row' }, [
		E('div', { 'class': 'tt-rl' }, [ E('h3', {}, title), descr ? E('div', { 'class': 'tt-rd' }, descr) : '' ].concat(left || [])),
		E('div', { 'class': 'tt-rr' }, right)
	]);
}
function section(title, kids, descr) {
	return E('div', { 'class': 'cbi-section' }, [
		title ? E('h3', {}, title) : '',
		descr ? E('div', { 'class': 'cbi-section-descr' }, descr) : '',
		E('div', { 'class': 'cbi-section-node' }, kids)
	]);
}
function row(title, widget, descr) {
	var sw = widget && widget.classList && widget.classList.contains('cbi-checkbox');
	return E('div', { 'class': 'cbi-value' + (sw ? ' tt-sw' : '') }, [
		E('label', { 'class': 'cbi-value-title' }, title),
		E('div', { 'class': 'cbi-value-field' }, [ widget, descr ? E('div', { 'class': 'cbi-value-description' }, descr) : '' ])
	]);
}
var LINK_RE = /^(https?:\/\/\S+|file:\/\/\/\S+|\/\S+)$/;
var LINK_ERR = 'Use a link (http:// or https://) or a file path on the router, e.g. /etc/tomato-tunnel/lists/ads.txt';
function isLocalLink(u) { return /^(\/|file:\/\/)/.test(u || ''); }
function uploadTo(file, path) {
	var fd = new FormData();
	fd.append('sessionid', rpc.getSessionID());
	fd.append('filename', path);
	fd.append('filedata', file);
	return fetch(L.env.cgi_base + '/cgi-upload', { 'method': 'POST', 'body': fd }).then(function(r) {
		return r.json().catch(function() { return {}; }).then(function(j) {
			if (!r.ok || j.failure) throw new Error(j.message || ('upload failed (HTTP ' + r.status + ')'));
			return j;
		});
	});
}
function pickFile(accept, fn) {
	var f = E('input', { 'type': 'file', 'accept': accept, 'style': 'display:none', 'change': function() { if (f.files && f.files[0]) fn(f.files[0]); f.value = ''; } });
	document.body.appendChild(f);
	f.click();
	setTimeout(function() { f.remove(); }, 60000);
}
function mfield(title, widget, hint) {
	return E('div', { 'class': 'tt-mf' }, [ E('label', { 'class': 'tt-mfl' }, title), widget, hint ? (hint.nodeType ? hint : E('div', { 'class': 'tt-mfh' }, hint)) : '' ]);
}
function mfoot(kids) {
	return E('div', { 'class': 'right tt-mfoot' }, kids.reduce(function(a, k) { if (a.length) a.push(' '); a.push(k); return a; }, []));
}
function textInput(value, oninput, attrs) {
	var a = { 'class': 'cbi-input-text', 'type': 'text', 'value': value == null ? '' : value, 'input': function(ev) { oninput(ev.target.value); } };
	Object.keys(attrs || {}).forEach(function(k) { a[k] = attrs[k]; });
	return E('input', a);
}
function select(value, options, onchange) {
	return E('select', { 'class': 'cbi-input-select', 'change': function(ev) { onchange(ev.target.value); } },
		options.map(function(o) { return E('option', { 'value': o[0], 'selected': o[0] === value ? '' : null }, o[1]); }));
}
function checkbox(checked, onchange) {
	var id = 'tt-cb-' + (++uid);
	return E('div', { 'class': 'cbi-checkbox' }, [
		E('input', { 'type': 'checkbox', 'id': id, 'checked': checked ? '' : null, 'change': function(ev) { onchange(ev.target.checked); } }),
		E('label', { 'for': id })
	]);
}
function button(label, kind, fn) {
	return E('button', { 'class': 'btn cbi-button cbi-button-' + kind + ' tt-cbtn', 'type': 'button', 'click': fn }, label);
}
function table(head, rows) {
	return E('table', { 'class': 'table tt-table' + (head ? ' tt-cards' : '') }, [
		head ? E('tr', { 'class': 'tr table-titles' }, head.map(function(h) { return E('th', { 'class': 'th left' }, h); })) : ''
	].concat(rows.map(function(r) {
		return E('tr', { 'class': 'tr' }, r.map(function(c, i) {
			var act = head && !head[i];
			return E('td', { 'class': 'td left' + (act ? ' tt-act' : ''), 'width': (!head && i === 0) ? '33%' : null, 'data-title': head && head[i] ? head[i] : null }, c);
		}));
	})));
}
var LVL = { 'OK': 'ok', 'WRN': 'warn', 'ERR': 'err', 'DBG': 'dbg', 'MSG': 'msg' };

function paintLog(box, text, max) {
	var lines = (text || '').split('\n').filter(function(l) { return l.length; });
	if (max) lines = lines.slice(-max);
	box.innerHTML = '';
	if (!lines.length) { box.appendChild(E('div', { 'class': 'tt-l dbg' }, 'No log yet.')); return; }
	lines.forEach(function(l) {
		var m = l.match(/^(\d\d:\d\d:\d\d)\s+\S+\s+(?:(OK|WRN|ERR|DBG|MSG) )?(.*)$/);
		if (!m) { box.appendChild(E('div', { 'class': 'tt-l' }, l)); return; }
		box.appendChild(E('div', { 'class': 'tt-l ' + (LVL[m[2]] || 'info') }, [
			E('span', { 'class': 'tt-t' }, m[1]), E('span', { 'class': 'tt-msg' }, m[3])
		]));
	});
}

function logText(text, max) {
	var lines = (text || '').split('\n').filter(function(l) { return l.length; });
	if (max) lines = lines.slice(-max);
	return lines.length ? lines.map(function(l) { return l.replace(/ (ERR|DBG) /, function(m, x) { return x === 'ERR' ? ' ✗ ' : ' · '; }); }).join('\n') : 'No log yet.';
}

function loadCss(href) {
	var el = document.getElementById('tt-css');
	if (el && el.getAttribute('href') === href) return el._ready || Promise.resolve();
	if (el) el.parentNode.removeChild(el);
	el = E('link', { 'id': 'tt-css', 'rel': 'stylesheet', 'href': href });
	el._ready = new Promise(function(done) {
		el.onload = el.onerror = function() { done(); };
		setTimeout(done, 1500);
	});
	document.head.appendChild(el);
	return el._ready;
}

return view.extend({
	load: function() {
		return Promise.all([
			ctl([ 'normalize' ]).then(function() { return uci.load(CONF); }),
			ctlJSON([ 'status' ]),
			ctlJSON([ 'update-cached' ]),
			ctl([ 'version' ]),
			ctl([ 'ifaces' ]),
			ctlJSON([ 'latency-cached' ]),
			ctlJSON([ 'zash-info' ]),
			Promise.resolve(''),
			uci.load('network').catch(function() {}),
			ctl([ 'wanlist' ]).then(function(t) {
				(t || '').split('\n').forEach(function(l) { var f = l.trim().split(/\s+/); if (f[0] && f[1]) L3[f[0]] = f[1]; });
			}).catch(function() {})
		]).then(function(data) {
			return loadCss(L.resource('tomato-tunnel/tt.css') + '?v=' + encodeURIComponent(window.TT_UI_VER || ((data[3] || '').trim() + '-80'))).then(function() { return data; });
		});
	},

	get: function(o, def) { var v = uci.get(CONF, 'main', o); return (v == null || v === '') ? def : v; },
	set: function(o, v) { uci.set(CONF, 'main', o, v); },
	profiles: function() {
		var list = uci.sections(CONF, 'profile');
		list.forEach(function(s, i) { s._i = i; });
		return list.sort(function(a, b) { return ((+a.order || 1000 + a._i) - (+b.order || 1000 + b._i)); });
	},
	activeId: function() {
		var id = this.get('profile', ''), ps = this.profiles();
		if (id && ps.some(function(p) { return p['.name'] === id; })) return id;
		return ps.length ? ps[0]['.name'] : '';
	},
	commit: function(msg) {
		return applyLocked().then(function(locked) {
			if (locked) return saveDirect();
			return uci.save().then(function() { return commitWait(CONF); });
		}).then(function() {
			return uci.load(CONF);
		}).then(function() {
			if (ui.changes && ui.changes.init) ui.changes.init();
			if (msg !== false) ui.addNotification(null, E('p', msg || 'Saved and applied.'), 'info');
			return true;
		}).catch(function(e) {
			var m = (e && e.message) || String(e);
			if (isDenied(e)) m = 'Access denied. Log in to LuCI again as root, then press Save once more.';
			ui.addNotification(null, E('p', 'Could not save: ' + m), 'danger');
			return false;
		});
	},

	render: function(data) {
		this.st = data[1] || { state: 'stopped' };
		this.upd = data[2] || {};
		this.version = (data[3] || '').trim() || (this.st.version || '');
		this.ifaces = (data[4] || '').split('\n').filter(function(x) { return x; });
		this.lat = data[5] && data[5].results ? data[5] : null;
		this.zash = data[6] || {};
		this.hist = [];
		this.sel = this.activeId();
		this.tab = (location.hash || '').replace('#', '');
		if (this.tab === 'status') this.tab = 'dashboard';
		if (this.tab === 'about') { this.tab = 'settings'; this.sub = 'about'; }
		if (!TABS.some(function(t) { return t[0] === this.tab; }, this)) this.tab = 'dashboard';

		var self = this;
		this.tabsEl = E('ul', { 'class': 'cbi-tabmenu' });
		this.bodyEl = E('div', { 'class': 'tt-wrap' });
		var root = E('div', { 'class': 'cbi-map tt-wrap' }, [
			this.bannerEl = E('div'),
			this.tabsEl,
			this.bodyEl
		]);
		this.show(this.tab);
		poll.add(function() { return self.refresh(); }, 2);
		return root;
	},

	show: function(tab) {
		var self = this;
		this.tab = tab;
		if (location.hash !== '#' + tab) history.replaceState(null, '', '#' + tab);
		this.tabsEl.innerHTML = '';
		TABS.forEach(function(t) {
			self.tabsEl.appendChild(E('li', { 'class': t[0] === tab ? 'cbi-tab' : 'cbi-tab-disabled' },
				E('a', { 'href': '#' + t[0], 'click': function(ev) { ev.preventDefault(); self.show(t[0]); } }, t[1])));
		});
		this.bannerEl.innerHTML = '';
		this.bannerEl.appendChild(this.renderBanner());
		this.refs = {};
		var body;
		switch (tab) {
		case 'accounts': body = this.renderAccounts(); break;
		case 'settings': body = this.renderSettings(); break;
		case 'usage': body = this.renderUsage(); break;
		case 'log': body = this.renderLog(); break;
		default: body = this.renderStatus();
		}
		this.bodyEl.innerHTML = '';
		body.forEach(function(k) { if (k) self.bodyEl.appendChild(k); });
		this.paintStatus();
		if (tab === 'accounts') { this.refs.gridKey = null; this.paintProfiles(); }
		if (tab === 'log') this.refreshLog();
	},

	refresh: function() {
		var self = this;
		if (document.hidden) return Promise.resolve();
		return ctlJSON([ 'status' ]).then(function(st) {
			self.st = st || { state: 'stopped' };
			self.sample();
			self.paintStatus();
			self.ticks = (self.ticks || 0) + 1;
			if (self.tab === 'accounts' && self.ticks % 5 === 0 && self.policy() === 'auto')
				ctlJSON([ 'latency-cached' ]).then(function(l) { if (l && l.results && (!self.lat || l.at !== self.lat.at)) { self.lat = l; self.paintProfiles(); } });
			if (self.tab === 'usage' && self.ticks % 15 === 0) return self.loadUsage();
			if (self.tab === 'dashboard' && self.ticks % ((self.sites && self.sites.at) ? 15 : 3) === 0) return self.loadSites(false);
			if (self.tab === 'log') return self.refreshLog();
			if (self.tab === 'settings' && self.sub === 'about' && self.updating) return self.refreshUpdateLog();
		});
	},

	refreshLog: function() {
		var self = this, r = this.refs;
		if (!r.log) return Promise.resolve();
		var short = this.tab === 'dashboard', n = short ? 12 : 1000;
		return ctl([ 'log-if', String(n), r.logN === n && r.logSize != null ? r.logSize : '' ]).then(function(out) {
			if (!r.log) return;
			var nl = out.indexOf('\n'), size = (nl < 0 ? out : out.slice(0, nl)).trim();
			if (size === '' || (r.logN === n && size === r.logSize)) return;
			r.logN = n;
			r.logSize = size;
			var txt = nl < 0 ? '' : out.slice(nl + 1);
			if (txt === r.lastLog) return;
			r.lastLog = txt;
			paintLog(r.log, txt, short ? 12 : 0);
			if (!short && self.autoScroll !== false) r.log.scrollTop = r.log.scrollHeight;
		});
	},

	renderBanner: function() {
		var mode = bannerKey(this.get('banner', 'tomato'));
		if (mode === 'default') mode = 'tomato';
		var plain = mode === 'none';
		var art = plain ? '' : mode === 'custom' ? E('img', { 'src': '/luci-static/tomato-tunnel/banner.img?' + (this.bannerStamp || 1), 'alt': '' }) : raw(bannerSvg(mode));
		var mid = plain || mode === 'custom' ? '' : bannerMid(mode);
		return E('div', { 'class': 'tt-banner' + (plain ? ' plain cbi-section' : '') + (mid ? ' tt-mid' : ''), 'style': 'max-height:110px;overflow:hidden' }, [ art,
			E('div', { 'class': 'tt-bt' }, [
				E('h2', { 'name': 'content', 'class': 'tt-name' }, raw(WM_BANNER)),
				E('span', { 'class': 'tt-sub' }, 'SSH · Payload · SSL/SNI · WebSocket · SlowDNS · Enhanced · ZiVPN · VLESS · VMess · Trojan')
			]),
			mid ? E('div', { 'class': 'tt-nym' }, raw(mid)) : '',
			E('div', { 'class': 'tt-bv' }, [
				E('span', { 'class': 'tt-ver tt-mono' }, 'v' + this.version),
				E('a', { 'class': 'tt-by', 'href': TG, 'target': '_blank', 'rel': 'noopener' }, 'by @dudulrealnofek')
			])
		]);
	},

	renderStatus: function() {
		var r = this.refs, self = this, out = [];
		if (this.upd && this.upd.available)
			out.push(E('div', { 'class': 'alert-message warning' }, [
				E('strong', {}, 'Update available: '), 'v' + this.upd.latest + ' is on GitHub (you have v' + this.version + '). ',
				E('a', { 'href': '#settings', 'click': function(ev) { ev.preventDefault(); self.sub = 'about'; self.show('settings'); } }, "See what's new")
			]));
		if (!this.profiles().length) {
			var step = function(n, on, t, d) {
				return E('li', { 'class': 'tt-step' + (on ? ' on' : '') }, [ E('span', { 'class': 'tt-stepn' }, String(n)), E('span', {}, [ E('strong', {}, t), E('span', { 'class': 'tt-ss' }, d) ]) ]);
			};
			out.push(trows([
				E('div', { 'class': 'tt-head' }, [ E('div', { 'class': 'tt-hl' }, [
					E('div', { 'class': 'tt-state' }, [ E('span', { 'class': 'tt-dotst tt-muted' }), E('span', { 'class': 'tt-muted' }, 'Not set up yet') ]),
					E('div', { 'class': 'tt-sub2' }, 'No account yet. Add one and press Start.')
				]) ]),
				trow('Get started', 'Three steps to tunnel your whole network.', [], [
				E('ol', { 'class': 'tt-steps' }, [
					step(1, true, 'Add your account', 'From your seller, or paste the account message / vless:// link.'),
					step(2, false, 'Press Start', 'The log shows each step while it connects.'),
					step(3, false, 'Turn on Start on boot', 'Settings › General, to connect after a restart.')
				]),
				E('div', { 'class': 'tt-actions' }, [
					button('Add account', 'add', function() { self.show('accounts'); self.newProfile(); }),
					button('Paste account text', 'action', function() { self.show('accounts'); self.importDialog(); })
				])
				])
			]));
			return out;
		}
		var stat = function(label, key, cls) {
			r[key] = E('div', { 'class': 'tt-sv ' + (cls || '') }, '—');
			r[key + 'Sub'] = E('div', { 'class': 'tt-ss' }, '');
			return E('div', { 'class': 'tt-stat' }, [ E('div', { 'class': 'tt-sl' }, label), r[key], r[key + 'Sub'] ]);
		};
		r.dash = true;
		r.stateEl = E('div', { 'class': 'tt-state' });
		r.subEl = E('div', { 'class': 'tt-sub2' });
		r.acts = E('div', { 'class': 'tt-actions tt-hacts' });
		r.swBox = E('div');
		r.noteBox = E('div');
		r.det = E('div', { 'class': 'tt-detline' });
		r.balBox = E('div');
		r.big = E('span', { 'class': 'tt-bign' }, '—');
		r.bigSub = E('div', { 'class': 'tt-bigs' });
		r.modemBox = E('div');
		r.modemRow = trow('Modems', 'Change IP per modem.', [], [ r.modemBox ]);
		r.modemRow.style.display = 'none';
		r.balRow = trow('Balance', 'Traffic per account.', [], [ r.balBox ]);
		r.balRow.style.display = 'none';
		r.siteBox = E('div', { 'class': 'tt-sites' });
		r.siteNote = E('div', { 'class': 'tt-note' });
		r.siteRow = trow('Site check', 'Through the tunnel, every 5 minutes while this page is open.', [], [ r.siteBox, r.siteNote ]);


		out.push(trows([
			E('div', { 'class': 'tt-head' }, [ E('div', { 'class': 'tt-hl' }, [ r.stateEl, r.subEl ]), r.acts ]),
			r.swBox,
			r.noteBox,
			trow('Status', 'Live speed.', [], [
				E('div', { 'class': 'tt-bigw' }, [ E('div', { 'class': 'tt-bigl' }, [ r.big, E('span', { 'class': 'tt-muted' }, 'download') ]), r.bigSub ]),
				E('div', { 'class': 'tt-stats' }, [ stat('Downloaded', 'dl'), stat('Uploaded', 'ul'), stat('Ping', 'ping', 'tt-okc'), stat('Today', 'today') ]),
				r.det
			]),
			r.siteRow,
			r.modemRow,
			r.balRow,
			this.renderThanks()
		]));
		this.loadSites(false);
		return out;
	},

	renderThanks: function() {
		var kids = [ 'Thanks to ' ];
		THANKS.forEach(function(t, i) {
			if (i) kids.push(' · ');
			kids.push(t[1] ? E('a', { 'href': t[1], 'target': '_blank', 'rel': 'noopener' }, t[0]) : t[0]);
			if (t[2]) kids.push(E('span', { 'class': 'tt-muted' }, ' (' + t[2] + ')'));
		});
		return E('div', { 'class': 'tt-thanks' }, kids);
	},

	loadSites: function(now) {
		var self = this;
		if (this.siteBusy) return Promise.resolve();
		this.siteBusy = !!now;
		if (now) this.paintSites();
		return ctlJSON([ now ? 'sites-check' : 'sites' ]).then(function(rep) {
			self.siteBusy = false;
			self.sites = rep || {};
			self.paintSites();
		});
	},

	paintSites: function() {
		var self = this, r = this.refs, rep = this.sites || {}, on = this.st && this.st.state === 'connected';
		if (!r.siteBox) return;
		r.siteBox.innerHTML = '';
		var list = rep.sites || [];
		if (!list.length) {
			r.siteBox.appendChild(E('em', { 'class': 'tt-muted' }, !on ? 'Shown when the tunnel is connected.' : (this.siteBusy || !rep.at ? 'Checking…' : 'No result yet.')));
		}
		list.forEach(function(x) {
			var ok = x.ms >= 0, cls = !ok ? 'tt-bad' : (x.ms < 300 ? 'tt-ok' : (x.ms < 800 ? 'tt-busy' : 'tt-bad'));
			r.siteBox.appendChild(E('div', { 'class': 'tt-site', 'title': ok ? x.name + ' ' + x.ms + ' ms' : x.name + ': ' + (x.err || 'failed') }, [
				E('div', { 'class': 'tt-sl' }, x.name),
				E('div', { 'class': 'tt-sv ' + cls }, ok ? String(x.ms) : 'fail'),
				E('div', { 'class': 'tt-ss' }, ok ? 'ms' : 'no reply')
			]));
		});
		r.siteNote.innerHTML = '';
		if (rep.at) {
			var d = new Date(rep.at * 1000);
			r.siteNote.appendChild(document.createTextNode('Last check ' + ('0' + d.getHours()).slice(-2) + ':' + ('0' + d.getMinutes()).slice(-2) + (rep.account ? ' via ' + rep.account : '') + ' · '));
		}
		r.siteNote.appendChild(on ? E('a', { 'href': '#', 'click': function(ev) { ev.preventDefault(); self.loadSites(true); } }, this.siteBusy ? 'Checking…' : 'Check now') : '');
	},

	paintChart: function() {
		var r = this.refs, h = this.hist || [];
		if (!r.chart) return;
		var W = 600, H = 120, n = 30, max = 1, off = n - h.length;
		var first = -1;
		h.forEach(function(s, i) { if (first < 0 && s && s.length >= 2) first = i; });
		var segs = first < 0 ? [] : [ h.slice(first).map(function(s, i) {
			var ok = s && s.length >= 2;
			return [ first + i, ok ? +s[0] || 0 : 0, ok ? +s[1] || 0 : 0 ];
		}) ];
		if (segs.length && (first > 0 || h.length < n)) segs[0].unshift([ first - 1, 0, 0 ]);
		segs = segs.map(function(sg) {
			return sg.map(function(s, i) {
				if (!s[1] && !s[2]) return s;
				var a = sg[i - 1] || s, b = sg[i + 1] || s;
				return [ s[0], (a[1] + 2 * s[1] + b[1]) / 4, (a[2] + 2 * s[2] + b[2]) / 4 ];
			});
		});
		segs.forEach(function(sg) { sg.forEach(function(s) { max = Math.max(max, s[1], s[2]); }); });
		max *= 1.15;
		var x = function(i) { return W * (off + i) / (n - 1); };
		var line = function(sg, k, cls) {
			var p = sg.map(function(s) { return [ x(s[0]), H - 3 - (H - 10) * s[k] / max ]; });
			if (p.length === 1) p = [ [ p[0][0] - 4, p[0][1] ], [ p[0][0], p[0][1] ] ];
			var d = smooth(p);
			if (!d) return '';
			return '<path class="' + cls + 'a" d="' + d + ' L' + p[p.length - 1][0].toFixed(1) + ',' + H + ' L' + p[0][0].toFixed(1) + ',' + H + ' Z"/>' +
				'<path class="' + cls + '" d="' + d + '"/>';
		};
		var gaps = '';
		h.forEach(function(s, i) {
			if (s && s.length >= 2) return;
			if (h.some(function(z, j) { return j < i && z && z.length >= 2; }))
				gaps += '<rect class="tt-cgap" x="' + (x(i) - W / (n - 1) / 2).toFixed(1) + '" y="0" width="' + (W / (n - 1)).toFixed(1) + '" height="' + H + '"/>';
		});
		var pts = 0;
		segs.forEach(function(sg) { pts += sg.length; });
		var grid = '<line x1="0" y1="30" x2="600" y2="30"/><line x1="0" y1="60" x2="600" y2="60"/><line x1="0" y1="90" x2="600" y2="90"/>';
		r.chart.innerHTML = '<svg viewBox="0 0 600 120" preserveAspectRatio="none" aria-hidden="true">' +
			'<g class="tt-cg">' + grid + '</g>' + gaps +
			segs.map(function(sg) { return line(sg, 1, 'tt-cd') + line(sg, 2, 'tt-cu'); }).join('') +
			'</svg>' + (pts > 1 ? '<div class="tt-cmax">' + fmtRate(max) + '</div>' : '');
	},

	paintStatus: function() {
		var r = this.refs, st = this.st || {}, self = this;
		if (!r || !r.dash) return;
		var s = st.state || 'stopped';
		var cls = 'tt-bad', txt = 'Stopped';
		if (s === 'connected') { cls = 'tt-ok'; txt = 'Connected'; }
		else if (s === 'connecting' || s === 'reconnecting' || s === 'starting') { cls = 'tt-busy'; txt = s === 'reconnecting' ? 'Reconnecting…' : 'Connecting…'; }
		else if (s === 'failed') { txt = 'Failed'; }
		var on = s === 'connected', live = s !== 'stopped';
		var actId = live && st.profile ? st.profile : this.activeId();
		var act = uci.get(CONF, actId) || {};
		var name = live && st.profile_name ? st.profile_name : (act.name || '');
		r.stateEl.innerHTML = '';
		r.stateEl.appendChild(E('span', { 'class': 'tt-dotst ' + cls }));
		r.stateEl.appendChild(E('span', { 'class': cls }, txt));
		if (name) r.stateEl.appendChild(E('span', { 'class': 'tt-sname' }, name + (live ? '' : ' (selected)')));
		var l = [];
		if (act['.name']) l.push(niceLabel(act));
		if (live) l.push({ tun: 'all LAN traffic', redirect: 'LAN TCP only', socks: 'SOCKS5 only' }[st.net_mode || this.get('net_mode', 'tun')] || '');
		if (on && st.since) l.push('up ' + fmtDur((st.updated || Date.now() / 1000) - st.since));
		if (st.changing_ip) l.push('changing IP…');
		else if (st.message && !on) l.push(st.message);
		r.subEl.innerHTML = '';
		r.subEl.appendChild(E('span', {}, l.filter(function(x) { return x; }).join(' · ')));

		r.big.textContent = on ? fmtRate(st.rate_rx) : '—';
		r.bigSub.innerHTML = '';
		r.bigSub.appendChild(E('span', {}, [ E('span', { 'class': 'tt-muted' }, 'upload '), E('span', { 'class': 'tt-mono tt-ul' }, on ? fmtRate(st.rate_tx) : '—'),
			E('span', { 'class': 'tt-muted' }, act['.name'] ? ' · ' + niceLabel(act) : '') ]));
		r.dl.textContent = live ? fmtBytes(st.rx) : '—';
		r.dlSub.textContent = live ? 'this session' : '';
		r.ul.textContent = live ? fmtBytes(st.tx) : '—';
		r.ulSub.textContent = live ? 'this session' : '';
		r.ping.textContent = on && st.ping_ms ? st.ping_ms + ' ms' : '—';
		r.pingSub.textContent = on && st.ping_ms ? (st.ping_ms < 150 ? 'good' : (st.ping_ms < 400 ? 'ok' : 'slow')) : '';
		r.today.textContent = st.today_bytes != null && live ? fmtBytes(st.today_bytes) : '—';
		var q = +this.get('usage_quota_gb', '0');
		r.todaySub.textContent = q > 0 && st.period_bytes != null ? Math.round(st.period_bytes / (q * 1073741824) * 100) + '% of the ' + q + ' GB warning' : 'through the tunnel';
		this.paintChart();

		var dkey = [ on, st.public_ip, st.country, st.isp, st.reconnects_today ].join('|');
		if (r.detKey !== dkey) {
			r.detKey = dkey;
			r.det.innerHTML = '';
			var part = function(k, v, c) { return E('span', { 'class': 'tt-dp' }, [ E('span', { 'class': 'tt-muted' }, k + ' '), E('span', { 'class': c || '' }, v) ]); };
			r.det.appendChild(part('Public IP', on && st.public_ip ? maskIP(st.public_ip) : '—', 'tt-mono'));
			r.det.appendChild(part('ISP', on ? ([ st.country, st.isp ].filter(function(x) { return x; }).join(' · ') || '—') : '—'));
			r.det.appendChild(part('Reconnects today', on ? String(st.reconnects_today || 0) : '—', 'tt-mono'));
		}

		this.paintBalance();
		r.swBox.innerHTML = '';
		if (live && st.switching)
			r.swBox.appendChild(E('div', { 'class': 'alert-message warning tt-swbox' }, [
				E('strong', {}, 'Switching to ' + st.switching + '… '),
				'Internet keeps working on ' + (st.profile_name || 'the current profile') + '. If the new profile fails, nothing changes. ',
				button('Cancel switch', 'neutral', function(ev) { ev.currentTarget.disabled = true; ctl([ 'cancel-switch' ]).then(function() { self.refresh(); }); })
			]));

		this.paintNotes();
		var ms = this.modems(), btns = this.get('ip_button', '1') !== '0';
		var ipBtn = ms.length === 1 && btns;
		this.paintModems(btns && ms.length > 1 ? ms : []);
		var key = (live ? 'on' : 'off') + (ipBtn ? (st.changing_ip ? 'C' : 'c') : '');
		if (r.actsKey !== key) {
			r.actsKey = key;
			r.acts.innerHTML = '';
			if (ipBtn) {
				var cb = button(st.changing_ip ? 'Changing IP…' : 'Change IP', 'neutral', function(ev) { self.changeIP(ev.currentTarget, ms[0].sid); });
				if (st.changing_ip) cb.disabled = true;
				r.acts.appendChild(cb);
			}
			if (!live) r.acts.appendChild(button('Start', 'positive', function(ev) { self.act(ev.currentTarget, 'start'); }));
			else {
				r.acts.appendChild(button('Restart', 'reload', function(ev) { self.act(ev.currentTarget, 'restart'); }));
				r.acts.appendChild(button('Stop', 'negative', function(ev) { self.act(ev.currentTarget, 'stop'); }));
				if (this.get('api_enabled', '1') !== '0') r.acts.appendChild(button('Zashboard', 'action', function() { self.openZash(); }));
			}
		}
		this.paintProfiles();
	},

	paintBalance: function() {
		var r = this.refs, st = this.st || {};
		if (!r.balBox) return;
		var list = (st.state && st.state !== 'stopped' && this.policy() === 'balance') ? (st.balance || []) : [];
		r.balBox.innerHTML = '';
		if (r.balRow) r.balRow.style.display = list.length ? '' : 'none';
		if (!list.length) return;
		var tot = list.reduce(function(a, b) { return a + (b.rate_rx || 0); }, 0) || 1;
		var isHidden = function(b) { return uci.get(CONF, b.key, 'dashboard') === '0'; };
		var hid = list.filter(isHidden);
		list = list.filter(function(b) { return !isHidden(b); });
		if (hid.length) r.balBox.appendChild(E('div', { 'class': 'tt-ss tt-balhid' }, hid.map(function(b) { return b.name; }).join(', ') +
			(hid.length > 1 ? ' are' : ' is') + ' hidden from the Dashboard but ' + (hid.length > 1 ? 'also carry' : 'also carries') + ' traffic' + (hid.some(function(b) { return b.main; }) ? ' (main account)' : '') + '.'));
		if (!list.length) return;
		r.balBox.insertBefore(E('div', { 'class': 'tt-bal' }, [
			E('div', { 'class': 'tt-balr tt-balh' }, [ E('span', {}, 'Account · modem'), E('span', {}, 'Speed now'), E('span', {}, 'Share of download'), E('span', {}, 'Flows') ])
		].concat(list.map(function(b) {
			var pct = b.state === 'connected' ? Math.round((b.rate_rx || 0) / tot * 100) : 0;
			return E('div', { 'class': 'tt-balr' }, [
				E('span', { 'class': 'tt-mn' }, [ E('strong', {}, b.name), E('span', { 'class': 'tt-ss' + (b.error ? ' tt-errc' : '') },
					(b.wan || 'system route') + (b.ping_ms > 0 ? ' · ' + b.ping_ms + ' ms' : '') + ((b.weight || 1) > 1 ? ' · weight ' + b.weight : '') + (b.main ? ' · main' : '') + (b.paused ? ' · paused, no answer' : '') + (b.state !== 'connected' ? ' · ' + (b.error || 'connecting…') : '')) ]),
				E('span', { 'class': 'tt-mono' }, [ E('span', { 'class': 'tt-dl' }, '↓ ' + fmtRate(b.rate_rx || 0)), ' ', E('span', { 'class': 'tt-ul' }, '↑ ' + fmtRate(b.rate_tx || 0)) ]),
				E('span', { 'class': 'tt-balp' }, [ E('span', { 'class': 'tt-qbar' }, E('i', { 'style': 'width:' + pct + '%' })), E('span', { 'class': 'tt-mono' }, pct + '%') ]),
				E('span', { 'class': 'tt-mono', 'title': 'TCP connections / UDP flows' }, String(b.streams || 0) + (b.udp ? ' + ' + b.udp + ' udp' : ''))
			]);
		}))), r.balBox.firstChild);
	},

	paintModems: function(ms) {
		var r = this.refs, self = this, st = this.st || {};
		if (!r.modemBox) return;
		var live = {};
		(st.modems || []).forEach(function(x) { live[x.id] = x; });
		var key = JSON.stringify([ ms.map(function(m) { return [ m.sid, m.name() ]; }), st.modems || [] ]);
		if (r.modemKey === key) return;
		r.modemKey = key;
		r.modemBox.innerHTML = '';
		if (r.modemRow) r.modemRow.style.display = ms.length ? '' : 'none';
		if (!ms.length) return;
		r.modemBox.appendChild(E('div', { 'class': 'tt-mgrid' }, ms.map(function(m) {
				var x = live[m.sid] || {};
				var msg = x.changing ? 'changing…' : (x.msg || '');
				var b = button(x.changing ? 'Changing…' : 'Change IP', x.tunnel ? 'action' : 'neutral', function(ev) { self.changeIP(ev.currentTarget, m.sid, m.name()); });
				if (x.changing) b.disabled = true;
				return E('div', { 'class': 'tt-mcard' + (x.tunnel ? ' on' : '') }, [
					E('div', { 'class': 'tt-mch' }, [ E('strong', {}, m.name()), x.tunnel ? E('span', { 'class': 'tt-mtag' }, 'TUNNEL') : '' ]),
					E('span', { 'class': 'tt-mono' }, x.ip || '—'),
					E('span', { 'class': 'tt-ss' + (x.changing ? ' tt-warnc' : '') }, msg || METHOD_NAMES[m.get('ip_method', 'none')]),
					b
				]);
			})));
	},

	changeIP: function(btn, id, name) {
		var self = this;
		if (!confirm('Change the IP' + (name ? ' of ' + name : '') + ' now? The tunnel reconnects if it goes out on this modem.')) return Promise.resolve();
		btn.disabled = true;
		return ctl([ 'changeip' ].concat(id ? [ id ] : [])).then(function() {
			ui.addNotification(null, E('p', 'Changing IP' + (name ? ' of ' + name : '') + '… progress is in the log.'), 'info');
			setTimeout(function() { self.refresh(); }, 800);
		});
	},

	paintNotes: function() {
		var r = this.refs, st = this.st || {}, self = this;
		if (!r.noteBox) return;
		var notes = [];
		var q = +this.get('usage_quota_gb', '0'), used = +st.period_bytes || 0;
		if (q > 0 && used >= q * 0.8 * 1073741824) {
			var pct = Math.round(used / (q * 1073741824) * 100);
			notes.push([ pct >= 100 ? 'error' : 'warning', 'Quota warning: ' + fmtBytes(used) + ' of ' + q + ' GB used this period (' + pct + '%).' ]);
		}
		var warn = +this.get('expiry_warn', '3');
		this.profiles().forEach(function(p) {
			var x = expInfo(p, warn);
			if (x && x.soon) notes.push([ 'warning', (p.name || p['.name']) + ' expires ' + (x.days < 1 ? 'today' : 'in ' + x.text.replace(' left', '')) + ' (' + dm(x.at) + '). Renew it on the server' + '.' ]);
		});
		var key = JSON.stringify(notes);
		if (r.noteKey === key) return;
		r.noteKey = key;
		r.noteBox.innerHTML = '';
		notes.forEach(function(n) { r.noteBox.appendChild(E('div', { 'class': 'alert-message ' + n[0] }, n[1])); });
	},

	policy: function() {
		var p = this.get('policy', '');
		if (p === 'manual' || p === 'fallback' || p === 'auto' || p === 'balance') return p;
		return this.get('failover', '1') === '0' ? 'manual' : 'fallback';
	},

	paintProfiles: function() {
		var r = this.refs, st = this.st || {}, self = this;
		if (!r.grid && !r.polEl) return;
		var live = (st.state || 'stopped') !== 'stopped';
		var pol = this.policy(), lat = (this.lat && this.lat.results) || {};
		var ps = this.profiles();
		var cur = live && st.profile ? st.profile : this.activeId();
		var lf = st.login_failed || {};
		var warn = +this.get('expiry_warn', '3');
		var balSt = {};
		(st.balance || []).forEach(function(b) { balSt[b.key] = b; });
		var key = [ pol, cur, live, st.switching || '', JSON.stringify(lat), JSON.stringify(lf), ps.map(function(p) { return p['.name'] + p.name + (p.expires || '') + (p.sub_status || '') + (p.wan || '') + (p.balance || '') + (p.balance_weight || ''); }).join(), new Date().getDate(),
			pol === 'balance' ? (st.balance || []).map(function(b) { return b.key + b.state + (b.error || '') + (b.paused ? 'p' : ''); }).join() : '' ].join('|');
		if (r.gridKey === key) return;
		r.gridKey = key;

		var POL = [ [ 'manual', 'Manual' ], [ 'fallback', 'Fallback' ], [ 'auto', 'Auto' ], [ 'balance', 'Balance' ] ];
		var HINT = {
			manual: 'Stays on one account.',
			fallback: 'Next account when one fails.',
			auto: 'Fastest account, checked every 5 min.',
			balance: 'Ticked cards share the traffic.'
		};
		r.polEl.innerHTML = '';
		POL.forEach(function(o) {
			r.polEl.appendChild(E('button', { 'type': 'button', 'class': 'btn cbi-button ' + (o[0] === pol ? 'cbi-button-action tt-on' : 'cbi-button-neutral'),
				'aria-pressed': o[0] === pol ? 'true' : 'false',
				'click': function(ev) {
					if (o[0] === pol) return;
					ev.currentTarget.disabled = true;
					ctl([ 'policy', o[0] ]).then(reloadConf).then(function() { r.gridKey = null; self.paintProfiles(); });
				} }, o[1]));
		});
		r.polHint.textContent = HINT[pol];
		if (!r.grid) {
			if (self.refs.list && self.lastPol !== pol) { self.lastPol = pol; self.paintList(); }
			return;
		}

		r.grid.innerHTML = '';
		if (!ps.length) { r.grid.appendChild(E('em', {}, 'No accounts yet. Add one in Accounts.')); return; }
		if (!ps.some(onDash)) { r.grid.appendChild(E('em', { 'class': 'tt-muted' }, 'All hidden. Turn on "Show on Dashboard" in Accounts.')); }
		var curP = ps.filter(function(p) { return p['.name'] === cur; })[0];
		var hidden = ps.filter(function(p) { return !onDash(p) && p['.name'] !== cur; }).length;
		ps = ps.filter(onDash);
		if (curP && !onDash(curP)) r.polHint.textContent += ' ' + (curP.name || cur) + ' is hidden.';
		if (hidden) r.polHint.textContent += ' ' + hidden + ' hidden, skipped.';
		ps.forEach(function(p) {
			var id = p['.name'], L = layers(p);
			var where = L.dns ? 'NS ' + (p.dns_domain || '?') : (p.host || '?') + ':' + (p.port || defPort(L));
			var isCur = id === cur, isSw = live && st.switching && st.switching === (p.name || id);
			var t = lat[id], badge = '—', bcls = 'tt-lat';
			if (t) {
				if (t.ms >= 0) { badge = t.ms + ' ms'; bcls += t.ms < 200 ? ' good' : (t.ms < 500 ? ' mid' : ' slow'); }
				else { badge = 'failed'; bcls += ' bad'; }
			}
			var failAt = lf[id];
			if (failAt) { badge = 'login failed'; bcls = 'tt-lat bad'; }
			var tag, tcls;
			if (failAt && !isCur) { tag = 'Login failed at ' + hhmm(failAt) + ' · locked or expired?'; tcls = 'tt-bad'; }
			else if (isCur) { tag = (live ? '● Active' : '● Selected') + (onDash(p) ? '' : ' · not on Dashboard'); tcls = 'tt-ok'; }
			else if (isSw) { tag = 'Connecting…'; tcls = 'tt-busy'; }
			else if (t && t.ms < 0) { tag = 'Failed the last test'; tcls = 'tt-bad'; }
			else { tag = live ? 'Click to switch' : 'Click to select'; tcls = 'tt-muted'; }
			var ex = expInfo(p, warn);
			if (ex && ex.expired && !isCur && pol !== 'manual') { tag = 'Skipped by Auto/Fallback'; tcls = 'tt-bad'; }
			var dis = !!(live && st.switching && !isCur);
			var go = function() { if (!isCur && !dis) self.switchTo(id, p.name || id, live); };
			if (pol === 'balance') {
				var bs = balSt[id], on = isCur || inBal(p);
				dis = false;
				if (isCur) { tag = live ? '● Main (fastest) · always in' : '● Main'; tcls = 'tt-ok'; }
				else if (!on) { tag = 'Not in Balance · click to add'; tcls = 'tt-muted'; }
				else if (bs && bs.state === 'connected' && bs.paused) { tag = 'In Balance · paused, no answer'; tcls = 'tt-busy'; }
				else if (bs && bs.state === 'connected') { tag = '● In Balance · ' + bs.streams + ' conn'; tcls = 'tt-ok'; }
				else if (bs && bs.error) { tag = 'In Balance · ' + bs.error; tcls = 'tt-bad'; }
				else { tag = live ? 'In Balance · connecting…' : 'In Balance'; tcls = live ? 'tt-busy' : 'tt-ok'; }
				go = function() {
					if (isCur) return;
					uci.set(CONF, id, 'balance', on ? '0' : '1');
					self.commit(false).then(function() { r.gridKey = null; self.paintProfiles(); });
				};
			}
			r.grid.appendChild(E('div', {
				'role': 'button',
				'tabindex': (isCur || dis) ? '-1' : '0',
				'aria-disabled': (isCur || dis) ? 'true' : 'false',
				'aria-pressed': pol === 'balance' && !isCur ? (inBal(p) ? 'true' : 'false') : null,
				'aria-current': isCur ? 'true' : null,
				'keydown': function(ev) { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); go(); } },
				'class': 'tt-tile tt-kt-' + kindKey(p) + (isCur ? ' cur' : '') + (isSw ? ' sw' : '') + (dis ? ' dis' : '') + (pol === 'balance' && !isCur && inBal(p) ? ' bal' : ''),
				'title': failAt ? 'Login refused (locked, expired or wrong password).' : (t ? (t.error || (t.target === 'live tunnel' ? 'Ping of the running tunnel' : 'Real delay: logged in and opened ' + (t.target || 'the check URL') + ' through this account')) : null),
				'click': go
			}, [
				E('span', { 'class': 'tt-tt' }, [ E('span', { 'class': 'tt-radio' }), E('strong', {}, p.name || id), E('span', { 'class': bcls }, badge) ]),
				E('span', { 'class': 'tt-td' }, niceLabel(p)),
				E('span', { 'class': 'tt-td tt-mono' }, where + (p.wan ? ' · via ' + p.wan : '') + (pol === 'balance' && (+p.balance_weight || 1) > 1 ? ' · weight ' + p.balance_weight : '')),
				E('span', { 'class': 'tt-tf' }, [ E('span', { 'class': 'tt-tg ' + tcls }, tag), ex ? E('span', { 'class': ex.cls }, ex.text) : '' ])
			]));
		});
	},

	switchTo: function(id, name, live) {
		var self = this;
		return this.commit(false).then(function(ok) {
			if (!ok) return;
			return ctl([ 'switch', id ]).then(reloadConf).then(function() {
			if (live) ui.addNotification(null, E('p', 'Switching to ' + name + '. The current tunnel stays up until it is ready.'), 'info');
			self.refs.gridKey = null;
			setTimeout(function() { self.refresh(); }, 600);
			if (self.refs.list) self.paintList();
			self.paintProfiles();
		}); });
	},

	testLatency: function(btn) {
		var self = this;
		btn.disabled = true;
		btn.classList.add('spin');
		return ctlJSON([ 'latency' ]).then(function(r) {
			if (r && r.results) self.lat = r;
			self.refs.gridKey = null;
			self.paintProfiles();
		}).finally(function() { btn.disabled = false; btn.classList.remove('spin'); });
	},

	sample: function() {
		var st = this.st || {};
		if (st.state === 'stopped') { this.hist = []; return; }
		if (Array.isArray(st.hist)) { this.hist = st.hist.slice(-30); return; }
		if (st.state !== 'connected') return;
		this.hist.push([ +st.rate_rx || 0, +st.rate_tx || 0 ]);
		if (this.hist.length > 30) this.hist.shift();
	},

	act: function(btn, what) {
		var self = this;
		var saved = this.profiles().filter(function(p) { return p['.name'] !== self.newId; });
		if (what !== 'stop' && !saved.length) {
			ui.addNotification(null, E('p', this.newId ? 'Save the new account first: press Save & connect under the form.' : 'Add an account in the Accounts tab first.'), 'warning');
			return this.show('accounts');
		}
		btn.disabled = true;
		if (what !== 'stop') this.cancelNew(true);
		var first = what === 'stop' ? Promise.resolve(true) : this.commit(false);
		return first.then(function(ok) {
			if (!ok) return;
			return ctl([ what ]).then(function() { setTimeout(function() { self.refresh(); }, 800); });
		})
			.finally(function() { btn.disabled = false; });
	},

	renderAccounts: function() {
		var self = this, r = this.refs;
		r.polEl = E('div', { 'class': 'tt-seg tt-pol', 'role': 'group', 'aria-label': 'Profile selection' });
		r.polHint = E('div', { 'class': 'tt-rd tt-polhint' });
		r.testBtn = E('button', { 'type': 'button', 'class': 'btn cbi-button cbi-button-neutral tt-ic', 'title': 'Test every account with a real login', 'aria-label': 'Test every account with a real login',
			'click': function(ev) { self.testLatency(ev.currentTarget); } }, raw(BOLT));
		this.refs.list = E('div');
		this.refs.pick = E('div');
		this.refs.editor = E('div');
		this.paintList();
		this.paintEditor();
		return [
			trows([ trow('Mode', '', [ r.polHint ], [ E('div', { 'class': 'tt-acctbar' }, [ r.polEl, r.testBtn ]) ]) ]),
			trows([ trow('Your accounts', 'Fallback tries them top to bottom.', [
				E('div', { 'class': 'tt-actions tt-lacts' }, [
					button('+ Add account', 'add', function() { self.cancelNew(true); self.newProfile(); }),
					button('Import', 'action', function() { self.importDialog(); }),
					button('Backup / restore', 'neutral', function() { self.backupDialog(); })
				])
			], [ this.refs.list ]) ]),
			this.refs.pick,
			this.refs.editor
		];
	},

	newProfile: function() {
		var sid = this.addProfile({}, true);
		this.newId = sid;
		this.paintList();
		this.paintEditor();
		var ed = this.refs.editor;
		if (ed) ed.scrollIntoView({ behavior: 'smooth', block: 'start' });
	},

	cancelNew: function(quiet) {
		var id = this.newId;
		if (!id) return;
		this.newId = null;
		if (uci.get(CONF, id)) uci.remove(CONF, id);
		if (this.get('profile', '') === id) this.set('profile', '');
		if (this.sel === id) { this.sel = null; this.draft = null; }
		if (!quiet) { this.paintList(); this.paintEditor(); }
	},

	backupDialog: function() {
		var self = this;
		ui.showModal('Backup and restore', [
			E('p', {}, 'Backups include passwords. Keep them private.'),
			E('div', { 'class': 'tt-actions' }, [
				button('Export all accounts (.json)', 'action', function() { self.exportProfiles(); }),
				button('Restore from file', 'action', function() { ui.hideModal(); self.restoreProfiles(); })
			]),
			E('div', { 'class': 'right' }, E('button', { 'class': 'btn cbi-button', 'click': ui.hideModal }, 'Close'))
		]);
	},

	paintList: function() {
		var self = this, ps = this.profiles(), list = this.refs.list, warn = +this.get('expiry_warn', '3');
		if (!list) return;
		list.innerHTML = '';
		var saved = ps.filter(function(p) { return p['.name'] !== self.newId; });
		if (!saved.length) { list.appendChild(E('em', { 'class': 'tt-muted' }, 'No accounts yet. Press + Add account.')); return; }
		var drag = null;
		var box = E('div', { 'class': 'tt-plist' });
		saved.forEach(function(p, i) {
			var id = p['.name'], L = layers(p);
			var where = L.dns ? 'NS ' + (p.dns_domain || '?') : (p.host || '?') + ':' + (p.port || defPort(L));
			var ex = expInfo(p, warn);
			var nm = p.name || id;
			var rowEl = E('div', { 'class': 'tt-pi tt-kt-' + kindKey(p) + (id === self.sel ? ' sel' : ''), 'draggable': 'true',
				'dragstart': function(ev) { drag = i; rowEl.classList.add('drag'); try { ev.dataTransfer.effectAllowed = 'move'; ev.dataTransfer.setData('text/plain', id); } catch (e) {} },
				'dragend': function() { rowEl.classList.remove('drag'); box.querySelectorAll('.tt-pi.over').forEach(function(x) { x.classList.remove('over'); }); },
				'dragover': function(ev) { if (drag == null || drag === i) return; ev.preventDefault(); rowEl.classList.add('over'); },
				'dragleave': function() { rowEl.classList.remove('over'); },
				'drop': function(ev) { ev.preventDefault(); rowEl.classList.remove('over'); if (drag != null && drag !== i) self.moveTo(saved[drag]['.name'], i); drag = null; }
			}, [
				E('span', { 'class': 'tt-grip', 'title': 'Drag to change the order', 'aria-hidden': 'true' }, '⠿'),
				E('span', { 'class': 'tt-pnum' }, String(i + 1)),
				E('div', { 'class': 'tt-pm' }, [
					E('div', { 'class': 'tt-pn' }, [ E('strong', {}, nm), ex ? E('span', { 'class': ex.cls }, ex.text) : '', onDash(p) ? '' : E('span', { 'class': 'tt-exp', 'title': 'Hidden, so Fallback and Auto skip it.' }, 'Not on Dashboard') ]),
					E('div', { 'class': 'tt-pd' }, [ niceLabel(p), ' · ', E('span', { 'class': 'tt-mono' }, where) ])
				]),
				E('div', { 'class': 'tt-pb' }, [
					E('button', { 'type': 'button', 'class': 'btn cbi-button cbi-button-neutral tt-icb', 'title': 'Move up', 'aria-label': 'Move ' + nm + ' up', 'disabled': i === 0 ? '' : null, 'click': function() { self.moveTo(id, i - 1); } }, '↑'),
					E('button', { 'type': 'button', 'class': 'btn cbi-button cbi-button-neutral tt-icb', 'title': 'Move down', 'aria-label': 'Move ' + nm + ' down', 'disabled': i === saved.length - 1 ? '' : null, 'click': function() { self.moveTo(id, i + 1); } }, '↓'),
					button('Edit', 'edit', function() { self.cancelNew(true); self.sel = id; self.draft = null; self.paintList(); self.paintEditor(); self.refs.editor.scrollIntoView({ behavior: 'smooth' }); }),
					button('Delete', 'remove', function() { self.deleteProfile(id); })
				])
			]);
			box.appendChild(rowEl);
		});
		list.appendChild(box);
		list.appendChild(E('div', { 'class': 'cbi-section-descr tt-dragh' }, 'Drag ⠿ or use ↑ ↓ to reorder. Fallback starts at the top.'));
	},

	addProfile: function(v, batch) {
		if (v.mode) {
			v.use_payload = (v.mode === 'ws' || v.mode === 'wss') ? '1' : '0';
			v.use_tls = v.mode === 'wss' ? '1' : '0';
			delete v.mode;
		}
		var n = 1, max = 0;
		while (uci.get(CONF, 'p' + n)) n++;
		var sid = uci.add(CONF, 'profile', 'p' + n);
		this.profiles().forEach(function(p) { max = Math.max(max, +p.order || 0); });
		var defs = { name: 'New profile', use_payload: '1', use_tls: '0', use_slowdns: '0', enhanced: '0', insecure: '1', port: '80', udpgw: '7300', order: String(max + 1) };
		if (v.type === 'zivpn') { defs.use_payload = '0'; defs.port = '5667'; delete defs.udpgw; }
		if (v.type === 'xray') { defs.use_payload = '0'; defs.port = '443'; delete defs.udpgw; }
		Object.keys(defs).forEach(function(k) { uci.set(CONF, sid, k, v[k] != null && v[k] !== '' ? v[k] : defs[k]); });
		Object.keys(v).forEach(function(k) { if (defs[k] == null && k !== 'order' && PROFILE_KEYS.indexOf(k) >= 0 && v[k] !== '') uci.set(CONF, sid, k, String(v[k])); });
		if (!this.get('profile', '')) this.set('profile', sid);
		this.sel = sid;
		this.draft = null;
		if (!batch) { this.paintList(); this.paintEditor(); }
		return sid;
	},

	importDialog: function() {
		var body = E('div', { 'class': 'tt-imp' });
		ui.showModal('Paste account text', [ body ]);
		this.importText(body);
	},

	importText: function(body) {
		var self = this;
		var ta = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'rows': '8', 'placeholder': 'tomatotunnel://…\nvless://… vmess://… trojan://…\nhost.example.com:80@user:pass\nssh://user:pass@host:22\n\nor an account message:\nHost : sg1.example.com\nUsername : dudul\nPassword : secret\nNS : ns.example.com\nPub key : 4f1a…\nExpired : 2026-12-20' });
		body.appendChild(E('div', { 'class': 'cbi-section-descr' }, 'Paste an account message, vless:// vmess:// trojan:// links or a share link. Unknown lines are skipped.'));
		body.appendChild(ta);
		body.appendChild(E('div', { 'class': 'right' }, [
			E('button', { 'class': 'btn cbi-button', 'click': ui.hideModal }, 'Cancel'), ' ',
			E('button', { 'class': 'btn cbi-button cbi-button-positive', 'click': function() {
				var t = ta.value.trim(), list = [], skipped = 0;
				t.split(/\s+/).forEach(function(w) {
					if (/^tomatotunnel:\/\//i.test(w)) {
						try { list.push(JSON.parse(b64dec(w.replace(/^tomatotunnel:\/\//i, '')))); } catch (e) {}
					} else if (/^(vless|vmess|trojan):\/\//i.test(w)) {
						var xv = parseXrayLink(w);
						if (xv && xv.reality) skipped++;
						else if (xv) list.push(xv);
					}
				});
				if (!list.length && skipped) { ui.addNotification(null, E('p', 'REALITY links are not supported (since 1.9.0).'), 'warning'); return; }
				if (!list.length) { var v = self.parseAccount(t); if (v) list.push(v); }
				if (!list.length) { ui.addNotification(null, E('p', 'Could not find host, username and password in that text.'), 'warning'); return; }
				ui.hideModal();
				self.cancelNew(true);
				list.forEach(function(v) { self.addProfile(v, true); });
				self.commit('Imported and saved ' + list.length + ' account' + (list.length > 1 ? 's' : '') + '. Press Start or Save & connect to use ' + (list.length > 1 ? 'them' : 'it') + '.')
					.then(function() { self.paintList(); self.paintEditor(); });
			} }, 'Read')
		]));
	},

	exportProfiles: function() {
		var list = this.profiles().map(function(p) {
			var o = {};
			PROFILE_KEYS.forEach(function(k) { if (p[k] != null && p[k] !== '') o[k] = p[k]; });
			return o;
		});
		var blob = new Blob([ JSON.stringify({ app: 'tomato-tunnel', version: this.version, exported: new Date().toISOString(), profiles: list }, null, 2) ], { type: 'application/json' });
		var a = E('a', { 'href': URL.createObjectURL(blob), 'download': 'tomato-tunnel-profiles.json' });
		document.body.appendChild(a); a.click(); a.remove();
	},

	restoreProfiles: function() {
		var self = this;
		var f = E('input', { 'type': 'file', 'accept': '.json,application/json', 'style': 'display:none', 'change': function(ev) {
			var file = ev.target.files[0];
			if (!file) return;
			var rd = new FileReader();
			rd.onload = function() {
				var j;
				try { j = JSON.parse(rd.result); } catch (e) { ui.addNotification(null, E('p', 'That is not a Tomato Tunnel backup.'), 'warning'); return; }
				var list = (j && j.profiles) || (Array.isArray(j) ? j : null);
				if (!list || !list.length) { ui.addNotification(null, E('p', 'No profiles in that file.'), 'warning'); return; }
				var have = {};
				self.profiles().forEach(function(p) { have[(p.name || '') + '|' + (p.host || '') + '|' + (p.user || '')] = 1; });
				var n = 0;
				list.forEach(function(p) {
					if (!p || typeof p !== 'object') return;
					if (have[(p.name || '') + '|' + (p.host || '') + '|' + (p.user || '')]) return;
					self.addProfile(p, true); n++;
				});
				self.paintList(); self.paintEditor();
				self.commit(n ? 'Restored ' + n + ' profile' + (n > 1 ? 's' : '') + '.' : 'Every profile in the file is already here.');
			};
			rd.readAsText(file);
			f.remove();
		} });
		document.body.appendChild(f);
		f.click();
	},

	shareLink: function(id) {
		var p = uci.get(CONF, id) || {}, o = {};
		PROFILE_KEYS.forEach(function(k) { if (k !== 'sub_status' && p[k] != null && p[k] !== '') o[k] = p[k]; });
		var link = 'tomatotunnel://' + b64enc(JSON.stringify(o));
		var ta = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'rows': '5', 'readonly': '', 'style': 'white-space:pre-wrap;word-break:break-all' }, link);
		ui.showModal('Share link: ' + (p.name || id), [
			E('div', { 'class': 'cbi-section-descr' }, 'Import via Accounts › Import. Includes the password.'),
			ta,
			E('div', { 'class': 'right' }, [
				E('button', { 'class': 'btn cbi-button', 'click': ui.hideModal }, 'Close'), ' ',
				E('button', { 'class': 'btn cbi-button cbi-button-action', 'click': function(ev) {
					ta.select();
					var done = function() { ev.target.textContent = 'Copied'; };
					if (navigator.clipboard && window.isSecureContext) navigator.clipboard.writeText(link).then(done, function() { document.execCommand('copy'); done(); });
					else { document.execCommand('copy'); done(); }
				} }, 'Copy')
			])
		]);
	},

	parseAccount: function(t) {
		t = (t || '').trim();
		var m = t.match(/^ssh:\/\/([^:@\s]+):([^@\s]+)@([^:\s\/]+)(?::(\d+))?/i);
		if (m) return { name: m[3], user: m[1], pass: m[2], host: m[3], port: m[4] || '22', mode: 'direct' };
		m = t.match(/^([^\s:@]+):(\d+)@([^:\s]+):(\S+)$/);
		if (m) return { name: m[1], host: m[1], port: m[2], user: m[3], pass: m[4], mode: +m[2] === 443 ? 'wss' : 'ws' };
		m = t.match(/^([^\s:@]+):([^\s@]+)@([^\s:]+):(\d+)$/);
		if (m) return { name: m[3], host: m[3], port: m[4], user: m[1], pass: m[2], mode: +m[4] === 443 ? 'wss' : 'ws' };
		var get = function(re) {
			var lines = t.split(/\r?\n/);
			for (var i = 0; i < lines.length; i++) {
				var l = lines[i].replace(/[•➤►▶❖◇◆■□●○✦✧⭐️*`|]/g, ' ');
				var mm = l.match(re);
				if (mm) return mm[1].trim();
			}
			return '';
		};
		var host = get(/^\s*(?:host|domain|hostname|server|ip)\s*[:=]\s*([^\s,]+)/i);
		var user = get(/^\s*(?:username|user)\s*[:=]\s*(\S+)/i);
		var pass = get(/^\s*(?:password|pass)\s*[:=]\s*(\S+)/i);
		if (!host || !user || !pass) return null;
		var ns = get(/^\s*(?:ns|ns host|nameserver|ns domain)\s*[:=]\s*(\S+)/i);
		var pk = get(/^\s*(?:pub ?key|public key|key)\s*[:=]\s*([0-9a-f]{64})/i);
		var ex = get(/^\s*(?:expired|expires|exp|expiry|aktif sampai|masa aktif)\s*(?:on)?\s*[:=]\s*(.+)$/i);
		var exd = '';
		var m1 = ex.match(/(\d{4})-(\d\d)-(\d\d)/), m2 = ex.match(/(\d{1,2})[ -]([A-Za-z]{3})[a-z]*[ -,]*(\d{4})/);
		if (m1) exd = m1[0];
		else if (m2 && MON.indexOf(m2[2].charAt(0).toUpperCase() + m2[2].slice(1, 3).toLowerCase()) >= 0)
			exd = m2[3] + '-' + ('0' + (MON.indexOf(m2[2].charAt(0).toUpperCase() + m2[2].slice(1, 3).toLowerCase()) + 1)).slice(-2) + '-' + ('0' + m2[1]).slice(-2);
		var wss = get(/^\s*port\s*(?:ws\s*)?(?:ssl|tls)[^:=]*[:=]\s*(\d+)/i);
		var ws = get(/^\s*port\s*(?:ssh\s*)?(?:ws|websocket|http)[^:=]*[:=]\s*(\d+)/i);
		var any = get(/^\s*port[^:=]*[:=]\s*(\d+)/i);
		var mode = ws ? 'ws' : (wss ? 'wss' : 'direct');
		var o = { name: host.split('.')[0].toUpperCase(), host: host, user: user, pass: pass, mode: mode, port: ws || wss || any || (mode === 'wss' ? '443' : (mode === 'ws' ? '80' : '22')) };
		if (exd) o.expires = exd;
		if (ns && pk && !ws && !wss) { delete o.mode; o.use_payload = '0'; o.use_tls = '0'; o.use_slowdns = '1'; o.dns_domain = ns; o.dns_pubkey = pk; delete o.port; }
		return o;
	},

	paintEditor: function() {
		var ed = this.refs.editor, id = this.sel;
		if (!ed) return;
		ed.innerHTML = '';
		if (!id || !uci.get(CONF, id)) return;
		this.initDraft(id);
		this.paintAdvanced();
	},

	initDraft: function(id) {
		if (this.draft && this.draft['.name'] === id) return;
		var s = uci.get(CONF, id), dd = {};
		Object.keys(s).forEach(function(k) { dd[k] = s[k]; });
		var L0 = layers(dd);
		dd.use_payload = L0.payload ? '1' : '0';
		dd.use_tls = L0.tls ? '1' : '0';
		dd.use_slowdns = L0.dns ? '1' : '0';
		dd.enhanced = L0.enh ? '1' : '0';
		dd.insecure = L0.insecure ? '1' : '0';
		delete dd.mode;
		this.draft = dd;
	},

	expiryRow: function(d) {
		var ex = expInfo(d, +this.get('expiry_warn', '3'));
		var inp = E('input', { 'class': 'cbi-input-text', 'type': 'date', 'value': (d.expires || '').slice(0, 10), 'input': function(ev) { d.expires = ev.target.value; }, 'change': function(ev) { d.expires = ev.target.value; } });
		return row('Expires on', inp, (ex ? ex.text + '. ' : '') + 'Optional. Reminder before it ends; expired = skipped.');
	},

	editorSection: function(rows, d, id, kind) {
		var self = this, isNew = id === this.newId;
		this.refs.testOut = E('div');
		var acts = isNew ? [
			button('Save & connect', 'apply', function() { self.saveDraft('run'); }),
			button('Test first', 'action', function(ev) { self.testProfile(ev.target); }),
			button('Cancel', 'neutral', function() { self.cancelNew(); })
		] : [
			button('Save & connect', 'apply', function() { self.saveDraft('run'); }),
			button('Save', 'save', function() { self.saveDraft(true); }),
			button('Test', 'action', function(ev) { self.testProfile(ev.target); }),
			button('Share link', 'neutral', function() { self.saveDraft(true).then(function() { self.shareLink(id); }); }),
			button('Delete', 'remove', function() { self.deleteProfile(id); })
		];
		this.refs.editor.appendChild(trows([ trow(isNew ? 'New account' : 'Edit: ' + (d.name || id), isNew ? 'Fill in the seller details, then connect.' : niceLabel(d), [],
			rows.concat([ E('div', { 'class': 'tt-actions' }, acts), this.refs.testOut ])) ]));
	},

	paintAdvanced: function() {
		var self = this, ed = this.refs.editor, id = this.sel;
		ed.innerHTML = '';
		if (!id || !uci.get(CONF, id)) return;
		if (!this.draft || this.draft['.name'] !== id) {
			var s = uci.get(CONF, id), dd = {};
			Object.keys(s).forEach(function(k) { dd[k] = s[k]; });
			var L0 = layers(dd);
			dd.use_payload = L0.payload ? '1' : '0';
			dd.use_tls = L0.tls ? '1' : '0';
			dd.use_slowdns = L0.dns ? '1' : '0';
			dd.enhanced = L0.enh ? '1' : '0';
			dd.insecure = L0.insecure ? '1' : '0';
			delete dd.mode;
			this.draft = dd;
		}
		var d = this.draft;
		var L = layers(d);
		var bind = function(k, attrs) { return textInput(d[k], function(v) { d[k] = v; }, attrs); };
		var isDns = L.dns, canEnh = L.payload;
		var rows = [];
		var flag = function(k, after) {
			return checkbox(d[k] === '1', function(v) {
				var before = defPort(layers(d));
				d[k] = v ? '1' : '0';
				if (k === 'use_payload' && !v) d.enhanced = '0';
				if (!d.port || d.port === before) d.port = defPort(layers(d));
				if (after !== false) self.paintEditor();
			});
		};
		var presetKey = (L.payload ? 'p' : '') + (L.tls ? 't' : '') + (L.enh ? 'e' : '') + (L.dns ? 'd' : '');
		var known = PRESETS.some(function(x) { return x[0] === presetKey; });

		var custom = !L.zivpn && !L.xray && !known;
		var payloadText = d.payload || '';
		var hint = [];
		if (L.dns) hint.push('carried over DNS (SlowDNS)');
		if (L.tls) hint.push('TLS with SNI');
		if (L.payload) hint.push(L.enh ? 'payload sent in parts at [split], all HTTP replies skipped (Enhanced)' : 'HTTP payload before SSH');

		rows.push(row('Profile name', bind('name')));
		rows.push(row('Connection', select(L.xray ? 'x' : (L.zivpn ? 'z' : (custom ? '*' : presetKey)), PRESETS.map(function(x) { return [ x[0], x[1] ]; }).concat(custom ? [ [ '*', layerLabel(L) + ' (custom)' ] ] : []).concat([ [ 'z', 'ZiVPN (UDP · Hysteria2)' ], [ 'x', 'Xray (VLESS / VMess / Trojan)' ] ]), function(v) {
			var before = defPort(layers(d));
			if (v === 'x') {
				d.type = 'xray'; d.use_payload = d.use_tls = d.use_slowdns = d.enhanced = '0';
				if (!d.port || d.port === before) d.port = '443';
				return self.paintEditor();
			}
			if (v === 'z') {
				d.type = 'zivpn'; d.use_payload = d.use_tls = d.use_slowdns = d.enhanced = '0';
				if (!d.port || d.port === before) d.port = '5667';
				return self.paintEditor();
			}
			if (d.type === 'zivpn' || d.type === 'xray') { d.type = ''; }
			if (v === '*') return;
			var x = PRESETS.filter(function(y) { return y[0] === v; })[0];
			d.use_payload = x[2] ? '1' : '0'; d.use_tls = x[3] ? '1' : '0'; d.enhanced = x[4] ? '1' : '0'; d.use_slowdns = x[5] ? '1' : '0';
			if (!d.port || d.port === before) d.port = defPort(layers(d));
			self.paintEditor();
		}), L.xray ? 'VLESS, VMess or Trojan with TLS. TCP + UDP.' : L.zivpn ? 'ZiVPN UDP tunnel. TCP + UDP, no UDPGW.' : (hint.length ? 'SSH ' + hint.join(' · ') + '.' : 'Plain SSH to the server.')));
		if (L.zivpn) {
			rows.push(row('Server host', bind('host', { 'placeholder': 'sg1.example.com', 'autocapitalize': 'off', 'spellcheck': 'false' })));
			rows.push(row('UDP port', bind('port', { 'inputmode': 'numeric', 'placeholder': '5667' }), '5667, or any port from 6000–19999.'));
			var zpw = bind('pass', { 'type': 'password', 'autocomplete': 'new-password', 'style': 'flex:1 1 auto;min-width:0;width:auto' });
			var zeye = E('button', { 'class': 'btn cbi-button cbi-button-neutral', 'type': 'button', 'style': 'flex:0 0 auto;margin:0', 'click': function() {
				var show = zpw.type === 'password';
				zpw.type = show ? 'text' : 'password';
				zeye.textContent = show ? 'Hide' : 'Show';
			} }, 'Show');
			rows.push(row('Password', E('div', { 'class': 'tt-inline' }, [ zpw, zeye ]), 'ZiVPN password. No username needed.'));
		}
		if (L.xray) rows = rows.concat(this.xrayRows(d));
		if (!L.zivpn && !L.xray) {
		if (custom) {
			rows.push(row('Payload', flag('use_payload')));
			if (L.payload) rows.push(row('Enhanced', flag('enhanced'), 'Split at [split], skip HTTP replies until SSH answers.'));
			rows.push(row('TLS / SSL', flag('use_tls')));
			rows.push(row('SlowDNS', flag('use_slowdns')));
		}

		if (!isDns) {
			rows.push(row('Server host', bind('host', { 'placeholder': 'sg1.example.com', 'autocapitalize': 'off', 'spellcheck': 'false' })));
			rows.push(row('Port', bind('port', { 'inputmode': 'numeric', 'placeholder': defPort(L) })));
		} else if (L.payload && /\[(host|port|host_port|ssh)\]/.test(payloadText)) {
			rows.push(row('Server host', bind('host', { 'placeholder': 'sg1.example.com', 'autocapitalize': 'off' }), 'Used for [host] in the payload.'));
		}

		if (isDns) rows = rows.concat(this.dnsRows(d));

		rows.push(row('Username', bind('user', { 'autocapitalize': 'off', 'spellcheck': 'false' })));
		var pw = bind('pass', { 'type': 'password', 'autocomplete': 'new-password', 'style': 'flex:1 1 auto;min-width:0;width:auto' });
		var eye = E('button', { 'class': 'btn cbi-button cbi-button-neutral', 'type': 'button', 'style': 'flex:0 0 auto;margin:0', 'click': function() {
			var show = pw.type === 'password';
			pw.type = show ? 'text' : 'password';
			eye.textContent = show ? 'Hide' : 'Show';
		} }, 'Show');
		rows.push(row('Password', E('div', { 'class': 'tt-inline' }, [ pw, eye ])));

		if (L.tls) {
			rows.push(row(L.payload ? 'Bug host / SNI' : 'SNI', bind('bug', { 'placeholder': 'bug.example.com', 'autocapitalize': 'off', 'spellcheck': 'false' }), L.payload ? 'Used as TLS SNI and for [bug] in the payload.' : 'Server name sent in the TLS handshake.'));
			rows.push(row('Allow insecure', flag('insecure'), 'Skip the certificate check (usual for bug hosts).'));
		} else if (L.payload) {
			rows.push(row('Bug host', bind('bug', { 'placeholder': 'bug.example.com', 'autocapitalize': 'off', 'spellcheck': 'false' }), 'Fills [bug]. [rotate=a;b] / [random=a;b] work.'));
		}

		if (L.payload) {
			var ta = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'rows': '5', 'wrap': 'soft', 'style': 'white-space:pre-wrap;word-break:break-all', 'spellcheck': 'false',
				'placeholder': L.tls ? TEMPLATES.wss : TEMPLATES.ws,
				'input': function(ev) {
					var had = /\[split\]/.test(d.payload || ''), hasNow = /\[split\]/.test(ev.target.value);
					d.payload = ev.target.value;
					if (had !== hasNow) { self.paintEditor(); var t2 = document.getElementById('tt-payload'); if (t2) { t2.focus(); t2.selectionStart = t2.selectionEnd = t2.value.length; } }
				} }, payloadText);
			ta.id = 'tt-payload';
			rows.push(row('Payload text', E('div', {}, [ ta,
				select('', [ [ '', 'Insert template…' ], [ 'ws', 'WebSocket (ws)' ], [ 'wss', 'WebSocket TLS (wss)' ], [ 'connect', 'CONNECT' ], [ 'enhanced', 'Enhanced example' ] ], function(v) {
					if (TEMPLATES[v]) { d.payload = TEMPLATES[v]; }
					self.paintEditor();
				}) ]),
				'Empty = default template. Tags: [bug] [host] [port] [crlf] [split]…'));
			if (/\[split\]/.test(payloadText))
				rows.push(row('[split] delay (ms)', bind('split_delay', { 'inputmode': 'numeric', 'placeholder': '1000' })));
		}

		if (!isDns) rows.push(row('Remote proxy', bind('proxy', { 'placeholder': 'ip:port (optional)' }), 'Connect through this proxy.'));
		if (L.payload) {
			var knownUA = UAS.some(function(u) { return u[0] === d.ua; });
			var cur = !d.ua ? UAS[0][0] : (knownUA ? d.ua : '*');
			rows.push(row('User-Agent [ua]', select(cur, UAS.concat([ [ '*', 'Custom…' ] ]), function(v) {
				d.ua = v === '*' ? (knownUA || !d.ua ? 'Custom' : d.ua) : v;
				self.paintEditor();
			})));
			if (d.ua && !knownUA) rows.push(row('Custom User-Agent', bind('ua')));
		}
		rows.push(row('UDPGW port', bind('udpgw', { 'inputmode': 'numeric', 'placeholder': '7300' }), 'UDP for games and calls; 0 = off.'));

		}

		rows.push(row('Go out through', select(d.wan || '', wanOptions(d.wan), function(v) { d.wan = v; }),
			'Modem this account uses. One modem: Auto.'));
		rows.push(row('Balance weight', select(d.balance_weight || '1', [ [ '1', '1 · normal' ], [ '2', '2' ], [ '3', '3' ], [ '4', '4' ], [ '5', '5 · most' ] ], function(v) { d.balance_weight = v === '1' ? '' : v; }),
			'Balance only. Higher = more connections.'));
		rows.push(this.expiryRow(d));
		rows.push(row('Show on Dashboard', checkbox(d.dashboard !== '0', function(v) { d.dashboard = v ? '' : '0'; }),
			'Off = spare: hidden, skipped by Fallback and Auto.'));
		this.editorSection(rows, d, id, 'custom');
	},

	dnsRows: function(d) {
		var self = this, rows = [];
		var bind = function(k, attrs) { return textInput(d[k], function(v) { d[k] = v; }, attrs); };
		rows.push(row('Nameserver (NS)', bind('dns_domain', { 'placeholder': 'ns.example.com', 'autocapitalize': 'off' })));
		rows.push(row('Public key', bind('dns_pubkey', { 'class': 'cbi-input-text tt-mono', 'placeholder': '64 hex characters', 'spellcheck': 'false' })));
		rows.push(row('Record type', select(d.dns_type || 'auto', [ [ 'auto', 'Automatic' ], [ 'txt', 'TXT' ], [ 'null', 'NULL' ], [ 'cname', 'CNAME' ], [ 'https', 'HTTPS' ], [ 'svcb', 'SVCB' ], [ 'dnskey', 'DNSKEY' ], [ 'a', 'A (slow)' ], [ 'aaaa', 'AAAA (slow)' ], [ 'ns', 'NS' ], [ 'mx', 'MX' ], [ 'srv', 'SRV' ] ], function(v) { d.dns_type = v; }),
			'Automatic tries each type. Some carrier DNS only passes HTTPS, SVCB or DNSKEY.'));
		rows.push(row('EDNS0 size', bind('dns_edns', { 'inputmode': 'numeric', 'placeholder': '1400' }),
			'512–4096. Default 1400.'));
		rows.push(row('KCP window', bind('dns_kcp_window', { 'inputmode': 'numeric', 'placeholder': '512' }),
			'32–4096. Default 512.'));
		rows.push(row('UDP sockets', select(d.dns_sockets || '1', [ [ '1', '1 · steady (default)' ], [ '2', '2' ], [ '4', '4 · faster on some carriers' ] ], function(v) { d.dns_sockets = v === '1' ? '' : v; }),
			'UDP ports for the queries. More can be faster on some carriers but less steady for downloads.'));
		rows.push(row('Extra polls', select(d.dns_polls || '1', [ [ '0', '0 · like 1.7.5' ], [ '1', '1 (default)' ], [ '2', '2' ], [ '3', '3' ], [ '4', '4' ] ], function(v) { d.dns_polls = v === '1' ? '' : v; }),
			'Extra queries per answer with data. More = faster download, but a busy resolver may drop them.'));
		var presets = [ [ 'auto', 'Auto (operator / modem DNS)' ], [ '1.1.1.1', '1.1.1.1 (UDP)' ], [ '8.8.8.8', '8.8.8.8 (UDP)' ], [ 'https://cloudflare-dns.com/dns-query', 'DoH Cloudflare' ], [ 'dot:dns.google:853', 'DoT Google' ] ];
		var isPresetVal = function(v) { return !v || presets.some(function(p) { return p[0] === v; }); };
		if (d._resCustom === undefined) d._resCustom = !isPresetVal(d.dns_resolver);
		rows.push(row('DNS resolver', select(d._resCustom ? '*' : (d.dns_resolver || '1.1.1.1'), presets.concat([ [ '*', 'Custom…' ] ]), function(v) {
			d._resCustom = v === '*';
			d.dns_resolver = d._resCustom ? (isPresetVal(d.dns_resolver) ? '' : d.dns_resolver) : v;
			self.paintEditor();
		}), 'Auto: operator DNS of the modem/phone (for XL OPOK). Custom: any DNS.'));
		if (d._resCustom) rows.push(row('Custom resolver', bind('dns_resolver', { 'placeholder': '1.2.3.4 · 1.2.3.4:53 · https://… · dot:host:853', 'autocapitalize': 'off', 'spellcheck': 'false' })));
		return rows;
	},

	xrayRows: function(d) {
		var self = this, rows = [], x = xd(d);
		d.x_proto = x.proto; d.x_net = x.net; d.x_sec = x.sec;
		var bind = function(k, attrs) { return textInput(d[k], function(v) { d[k] = v; }, attrs); };
		var mono = { 'class': 'cbi-input-text tt-mono', 'spellcheck': 'false', 'autocapitalize': 'off' };
		var seg = function(key, opts, off, after) {
			return E('div', { 'class': 'tt-seg', 'role': 'group' }, opts.map(function(o) {
				var on = d[key] === o[0], dis = off ? off(o[0]) : false;
				return E('button', { 'type': 'button', 'class': 'btn cbi-button ' + (on ? 'cbi-button-action tt-on' : 'cbi-button-neutral'), 'aria-pressed': on ? 'true' : 'false', 'disabled': dis ? '' : null,
					'click': function() { if (on || dis) return; d[key] = o[0]; if (after) after(o[0]); self.paintEditor(); } }, o[1]);
			}));
		};
		var link = E('input', { 'class': 'cbi-input-text tt-mono', 'type': 'text', 'placeholder': 'vless://…  vmess://…  trojan://…', 'spellcheck': 'false', 'autocapitalize': 'off' });
		var fill = E('button', { 'class': 'btn cbi-button cbi-button-action', 'type': 'button', 'click': function() {
			var v = parseXrayLink(link.value);
			if (!v) { ui.addNotification(null, E('p', 'That is not a vless://, vmess:// or trojan:// link.'), 'warning'); return; }
			if (v.reality) { ui.addNotification(null, E('p', 'REALITY links are not supported (since 1.9.0).'), 'warning'); return; }
			var keep = d.name && d.name !== 'New profile';
			[ 'host', 'port', 'uuid', 'pass', 'x_path', 'x_host', 'x_service', 'x_mode', 'x_flow', 'sni', 'fp', 'pbk', 'sid', 'spx', 'pcs', 'vcn' ].forEach(function(k) { d[k] = ''; });
			Object.keys(v).forEach(function(k) { if (k !== 'name' || !keep) d[k] = v[k]; });
			self.paintEditor();
			ui.addNotification(null, E('p', 'Filled from the link: ' + xrayLabel(d) + '. Check it, then Save & connect.'), 'info');
		} }, 'Fill');
		rows.push(row('Import from link', E('div', { 'class': 'tt-inline' }, [ link, fill ]), 'Paste the link; fields fill in by themselves.'));
		var xdns = x.dns;
		rows.push(row('Protocol', seg('x_proto', XPROTO)));
		rows.push(row('Address', bind('host', { 'placeholder': 'sg1.example.com', 'autocapitalize': 'off', 'spellcheck': 'false' }),
			xdns ? 'Server domain (sent as Host).' : 'Server domain, or bug host / IP (then server in Host/SNI).'));
		rows.push(row('Port', bind('port', { 'inputmode': 'numeric', 'placeholder': x.sec === 'none' ? '80' : '443' })));
		if (x.proto === 'trojan') {
			var pw = bind('pass', { 'type': 'password', 'autocomplete': 'new-password', 'style': 'flex:1 1 auto;min-width:0;width:auto' });
			var eye = E('button', { 'class': 'btn cbi-button cbi-button-neutral', 'type': 'button', 'style': 'flex:0 0 auto;margin:0', 'click': function() {
				var show = pw.type === 'password'; pw.type = show ? 'text' : 'password'; eye.textContent = show ? 'Hide' : 'Show';
			} }, 'Show');
			rows.push(row('Password', E('div', { 'class': 'tt-inline' }, [ pw, eye ]), 'Trojan password from your seller.'));
		} else {
			rows.push(row('UUID', bind('uuid', Object.assign({ 'placeholder': 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx' }, mono)), x.proto === 'vmess' ? 'VMess encryption is set to auto.' : null));
		}
		rows.push(row('Transport', seg('x_net', XNET, function(v) { return xdns ? (v === 'tcp' || v === 'grpc') : x.pay ? (v === 'grpc' || v === 'xhttp') : false; }),
			xdns ? 'Over SlowDNS: WebSocket, HTTPUpgrade or XHTTP.' : x.pay ? 'With payload: TCP, WebSocket or HTTPUpgrade.' : 'Must match the server.'));
		if (x.net === 'ws' || x.net === 'httpupgrade' || x.net === 'xhttp') {
			rows.push(row('Path', bind('x_path', Object.assign({ 'placeholder': xdns ? (x.proto === 'trojan' ? '/trojan-ws' : '/' + x.proto) : '/' }, mono)), xdns ? 'Tomato: /vless, /vmess or /trojan-ws.' : 'Must match the server.'));
			rows.push(row('Host header', bind('x_host', { 'placeholder': x.net === 'xhttp' ? 'optional' : 'server domain', 'autocapitalize': 'off', 'spellcheck': 'false' }),
				x.net === 'xhttp' ? 'Leave empty to use SNI.' : x.pay ? 'Server domain. Goes in Xray\'s own request, after the payload.' : 'Server domain if Address is a bug host.'));
		}
		if (x.net === 'xhttp') rows.push(row('Mode', select(d.x_mode || 'auto', [ [ 'auto', 'Auto' ], [ 'packet-up', 'packet-up' ], [ 'stream-up', 'stream-up' ], [ 'stream-one', 'stream-one' ] ], function(v) { d.x_mode = v; }), 'Auto unless your seller says otherwise.'));
		if (x.net === 'grpc') rows.push(row('Service name', bind('x_service', Object.assign({ 'placeholder': 'vless-grpc' }, mono)), 'gRPC service name from the server.'));
		rows.push(row('Over SlowDNS', checkbox(xdns, function(v) {
			d.use_slowdns = v ? '1' : '0';
			if (v) { d.x_sec = 'none'; d.x_flow = ''; if (d.x_net === 'tcp' || d.x_net === 'grpc') d.x_net = 'ws'; }
			self.paintEditor();
		}), 'Xray through the DNS tunnel (Tomato 3.8+). Slow, like SSH SlowDNS.'));
		if (xdns) return rows.concat(this.dnsRows(d));
		if (x.payOK) rows.push(row('Payload', checkbox(x.pay, function(v) {
			d.use_payload = v ? '1' : '0';
			if (!v) d.enhanced = '0';
			else { d.x_flow = ''; if (!d.ua) d.ua = UAS[0][0]; }
			self.paintEditor();
		}), 'Send your own HTTP request first, then Xray\'s request (TCP, WebSocket, HTTPUpgrade).'));
		rows.push(row('Security', seg('x_sec', XSEC, null, function(v) {
			d.x_flow = ''; d.pbk = ''; d.sid = ''; d.spx = ''; d.fp = '';
			if ((d.port === '80' && v !== 'none') ) d.port = '443';
			if (d.port === '443' && v === 'none') d.port = '80';
		})));
		if (x.sec === 'tls') {
			rows.push(row('SNI', bind('sni', { 'placeholder': 'server domain', 'autocapitalize': 'off', 'spellcheck': 'false' }), 'TLS name. Use the bug host if your package checks SNI.'));
			rows.push(row('Allow insecure', checkbox(d.insecure !== '0', function(v) { d.insecure = v ? '1' : '0'; }), 'Skip the certificate check (bug host SNI).'));
		}
		return rows.concat(this.xrayPayloadRows(d, x));
	},

	xrayPayloadRows: function(d, x) {
		var self = this, rows = [];
		var bind = function(k, attrs) { return textInput(d[k], function(v) { d[k] = v; }, attrs); };
		if (!x.pay) return rows;
		rows.push(row('Enhanced', checkbox(x.enh, function(v) { d.enhanced = v ? '1' : '0'; self.paintEditor(); }),
			'Split at [split], skip every HTTP reply until Xray gets its answer (101).'));
		if (x.sec === 'tls')
			rows.push(row('Send payload', select(d.x_paypos || 'inside', [ [ 'inside', 'Inside TLS' ], [ 'before', 'Before TLS' ] ], function(v) { d.x_paypos = v === 'inside' ? '' : v; }),
				'Inside TLS = after the handshake (usual). Before TLS = plain text, then Xray\'s TLS.'));
		rows.push(row('Bug host', bind('bug', { 'placeholder': 'bug.example.com', 'autocapitalize': 'off', 'spellcheck': 'false' }), 'Fills [bug]. [rotate=a;b] / [random=a;b] work.'));
		var payloadText = d.payload || '';
		var ta = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'rows': '5', 'wrap': 'soft', 'style': 'white-space:pre-wrap;word-break:break-all', 'spellcheck': 'false',
			'placeholder': XTEMPLATES.plain,
			'input': function(ev) {
				var had = /\[split\]/.test(d.payload || ''), hasNow = /\[split\]/.test(ev.target.value);
				d.payload = ev.target.value;
				if (had !== hasNow) { self.paintEditor(); var t2 = document.getElementById('tt-payload'); if (t2) { t2.focus(); t2.selectionStart = t2.selectionEnd = t2.value.length; } }
			} }, payloadText);
		ta.id = 'tt-payload';
		rows.push(row('Payload text', E('div', {}, [ ta,
			select('', [ [ '', 'Insert template…' ], [ 'plain', 'Simple GET' ], [ 'connect', 'CONNECT' ], [ 'enhanced', 'Enhanced example' ] ], function(v) {
				if (XTEMPLATES[v]) { d.payload = XTEMPLATES[v]; if (v === 'enhanced') d.enhanced = '1'; }
				self.paintEditor();
			}) ]),
			'Empty = Simple GET. Same tags as SSH: [bug] [host] [port] [crlf] [split] [delay] [ua]… Xray\'s own request is added after it by itself.'));
		if (/\[split\]/.test(payloadText))
			rows.push(row('[split] delay (ms)', bind('split_delay', { 'inputmode': 'numeric', 'placeholder': '1000' })));
		rows.push(row('Remote proxy', bind('proxy', { 'placeholder': 'ip:port (optional)' }), 'Connect through this proxy. Empty = straight to Address.'));
		var knownUA = UAS.some(function(u) { return u[0] === d.ua; });
		var cur = !d.ua ? UAS[0][0] : (knownUA ? d.ua : '*');
		rows.push(row('User-Agent [ua]', select(cur, UAS.concat([ [ '*', 'Custom…' ] ]), function(v) {
			d.ua = v === '*' ? (knownUA || !d.ua ? 'Custom' : d.ua) : v;
			self.paintEditor();
		})));
		if (d.ua && !knownUA) rows.push(row('Custom User-Agent', bind('ua')));
		return rows;
	},



	saveDraft: function(apply) {
		var d = this.draft, id = this.sel, self = this;
		if (!d) return Promise.resolve();
		uci.unset(CONF, id, 'mode');
		PROFILE_KEYS.forEach(function(k) {
			var v = d[k];
			if (v == null || v === '') uci.unset(CONF, id, k);
			else uci.set(CONF, id, k, (k === 'pass' || k === 'payload') ? v : String(v).trim());
		});
		this.draft = null;
		if (this.newId === id) this.newId = null;
		var p;
		if (apply === 'run') {
			this.set('profile', id);
			p = this.commit(false).then(function(ok) { if (ok) return self.runAfterSave(false); });
		} else if (apply) {
			p = this.commit(false).then(function(ok) {
				if (!ok) return;
				return ctlJSON([ 'status' ]).then(function(st) {
					if (st && st.state && st.state !== 'stopped') return ctl([ 'reload' ]);
				});
			});
		} else {
			p = uci.save().then(function() {
				ui.addNotification(null, E('p', 'Saved (not applied yet). Use Save & Apply to connect with it.'), 'info');
			});
		}
		return p.then(function() { self.paintList(); self.paintEditor(); });
	},

	runAfterSave: function(onlyIfRunning) {
		var self = this;
		if (!this.profiles().length) return Promise.resolve();
		return ctlJSON([ 'status' ]).then(function(st) {
			var live = st && st.state && st.state !== 'stopped';
			if (!live && onlyIfRunning) { ui.addNotification(null, E('p', 'Saved.'), 'info'); return; }
			ui.addNotification(null, E('p', live ? 'Saved — restarting the tunnel…' : 'Saved — starting the tunnel…'), 'info');
			return ctl([ live ? 'restart' : 'start' ]).then(function() { setTimeout(function() { self.refresh(); }, 800); });
		});
	},

	move: function(id, dir) {
		var ps = this.profiles(), i = ps.findIndex(function(p) { return p['.name'] === id; });
		return this.moveTo(id, i + dir);
	},

	moveTo: function(id, to) {
		var self = this, ps = this.profiles().filter(function(p) { return p['.name'] !== self.newId; });
		var i = ps.findIndex(function(p) { return p['.name'] === id; });
		if (i < 0 || to < 0 || to >= ps.length || to === i) return Promise.resolve();
		var it = ps.splice(i, 1)[0];
		ps.splice(to, 0, it);
		ps.forEach(function(p, n) { uci.set(CONF, p['.name'], 'order', String(n + 1)); });
		this.paintList();
		return this.commit(false).then(function() { self.paintList(); });
	},

	deleteProfile: function(id) {
		var self = this, s = uci.get(CONF, id);
		if (!confirm('Delete profile "' + ((s && s.name) || id) + '"?')) return;
		uci.remove(CONF, id);
		if (this.get('profile', '') === id) this.set('profile', '');
		this.draft = null;
		this.sel = null;
		return this.commit('Profile deleted.').then(function() { self.sel = self.activeId(); self.paintList(); self.paintEditor(); });
	},

	testProfile: function(btn) {
		var id = this.sel, out = this.refs.testOut;
		btn.disabled = true;
		out.innerHTML = '';
		out.appendChild(E('p', {}, E('em', { 'class': 'spinning' }, 'Saving and testing… (up to 60 s)')));
		return this.saveDraft(true).then(function() { return ctlJSON([ 'test', id ]); }).then(function(r) {
			out = this.refs.testOut;
			out.innerHTML = '';
			var ok = r && r.ok;
			var head = ok
				? (r.banner || '') + ' · ' + (r.kex || '') + (r.legacy ? ' (legacy)' : '') + ' · ' + r.ms + ' ms' + (r.check_ms ? ' · check URL ' + r.check_ms + ' ms' : '')
				: ((r && r.error) || 'no answer');
			out.appendChild(E('div', { 'class': 'alert-message ' + (ok && !r.error ? 'success' : (ok ? 'warning' : 'error')) }, [
				E('strong', {}, ok ? 'Connected: ' : 'Failed: '), head, ok && r.error ? ' · ' + r.error : ''
			]));
			if (r && r.log && r.log.length) {
				var box = E('div', { 'class': 'tt-logbox' });
				paintLog(box, r.log.join('\n'));
				out.appendChild(box);
			}
		}.bind(this)).finally(function() { btn.disabled = false; });
	},

	renderUsage: function() {
		var self = this, r = this.refs;
		r.uTiles = E('div', { 'class': 'tt-stats' });
		r.uRange = E('div', { 'class': 'tt-seg', 'role': 'group', 'aria-label': 'Range' });
		r.uBars = E('div', { 'class': 'tt-bars' });
		r.uTitle = E('span');
		r.uGrid = E('div', { 'class': 'tt-ugl' });
		r.uAxis = E('div', { 'class': 'tt-baxis' });
		r.uProf = E('div', { 'class': 'tt-ubox' });
		r.uDev = E('div', { 'class': 'tt-ubox' });
		this.uRange = this.uRange || 'd30';
		var g = function(o, d) { return self.get(o, d); };
		this.loadUsage();
		return [ trows([
			trow('Usage', 'Tunnel traffic. Saved every 10 min and on Stop.', [], [
				r.uTiles,
				E('div', { 'class': 'tt-chart' }, [
					E('div', { 'class': 'tt-chart-h' }, [ r.uTitle, r.uRange ]),
					E('div', { 'class': 'tt-ubars' }, [ r.uGrid, r.uBars ]),
					r.uAxis
				]),
				E('div', { 'class': 'tt-ugrid' }, [ r.uProf, r.uDev ])
			]),
			trow('Usage settings', 'Kept 90 days, months 2 years.', [], [
				E('div', { 'class': 'tt-uset' }, [
					E('label', {}, [ E('span', {}, 'Period starts on day'), textInput(g('usage_reset_day', '1'), function(v) { self.set('usage_reset_day', v.trim()); }, { 'inputmode': 'numeric' }), E('span', { 'class': 'tt-ss' }, '1–28') ]),
					E('label', {}, [ E('span', {}, 'Warn at GB per period'), textInput(g('usage_quota_gb', '0'), function(v) { self.set('usage_quota_gb', v.trim()); }, { 'inputmode': 'numeric' }), E('span', { 'class': 'tt-ss' }, '0 = off') ]),
					button('Save', 'save', function() { self.commit('Usage settings saved.').then(function() { self.paintUsage(); }); }),
					E('a', { 'href': '#', 'class': 'tt-ureset', 'click': function(ev) {
						ev.preventDefault();
						if (!confirm('Delete all usage statistics?')) return;
						ctl([ 'usage-reset' ]).then(function() { return self.loadUsage(); });
					} }, 'Reset usage…')
				]),
				E('div', { 'class': 'tt-note' }, 'Per device needs TUN mode. Notice at 80% and 100% of the warning.')
			])
		]) ];
	},

	loadUsage: function() {
		var self = this;
		return ctlJSON([ 'usage' ]).then(function(u) { self.usage = u || {}; self.paintUsage(); });
	},

	paintUsage: function() {
		var self = this, r = this.refs, u = this.usage || {}, days = u.days || {}, months = u.months || {};
		if (!r.uBars) return;
		var key = function(d) { return d.getFullYear() + '-' + ('0' + (d.getMonth() + 1)).slice(-2) + '-' + ('0' + d.getDate()).slice(-2); };
		var now = new Date(), today = days[key(now)] || { rx: 0, tx: 0 };
		var rd = Math.min(28, Math.max(1, +this.get('usage_reset_day', '1') || 1));
		var ps = new Date(now.getFullYear(), now.getMonth(), rd);
		if (now < ps) ps = new Date(now.getFullYear(), now.getMonth() - 1, rd);
		var pe = new Date(ps.getFullYear(), ps.getMonth() + 1, rd);
		var per = 0, nd = 0;
		Object.keys(days).forEach(function(k) { if (k >= key(ps)) per += days[k].rx + days[k].tx; });
		nd = Math.max(1, Math.ceil((now - ps) / 86400000));
		var avg = per / nd, proj = avg * Math.round((pe - ps) / 86400000);
		var q = +this.get('usage_quota_gb', '0');
		var tile = function(l, v, sub, cls, bar) {
			return E('div', { 'class': 'tt-stat' }, [ E('div', { 'class': 'tt-sl' }, l), E('div', { 'class': 'tt-sv ' + (cls || '') }, v), bar || '', E('div', { 'class': 'tt-ss' }, sub) ]);
		};
		r.uTiles.innerHTML = '';
		r.uTiles.appendChild(tile('Today', fmtBytes(today.rx + today.tx), [ E('span', { 'class': 'tt-dl' }, '↓ ' + fmtBytes(today.rx)), ' · ', E('span', { 'class': 'tt-ul' }, '↑ ' + fmtBytes(today.tx)) ]));
		r.uTiles.appendChild(tile('This period (since ' + dm(ps) + ')', fmtBytes(per), 'resets on day ' + rd));
		if (q > 0) {
			var pct = Math.round(per / (q * 1073741824) * 100);
			r.uTiles.appendChild(tile('Quota warning', pct + '%', 'of ' + q + ' GB', pct >= 100 ? 'tt-bad' : (pct >= 80 ? 'tt-busy' : ''),
				E('div', { 'class': 'tt-qbar' }, E('i', { 'style': 'width:' + Math.min(100, pct) + '%' }))));
		} else r.uTiles.appendChild(tile('Quota warning', 'off', 'set it below'));
		r.uTiles.appendChild(tile('Daily average', fmtBytes(avg), 'at this rate: ' + fmtBytes(proj) + ' by ' + dm(new Date(pe - 86400000))));

		r.uRange.innerHTML = '';
		[ [ 'd7', '7 days' ], [ 'd30', '30 days' ], [ 'm', 'Months' ] ].forEach(function(o) {
			r.uRange.appendChild(E('button', { 'type': 'button', 'class': 'btn cbi-button ' + (self.uRange === o[0] ? 'cbi-button-action tt-on' : 'cbi-button-neutral'),
				'click': function() { self.uRange = o[0]; self.uSel = null; self.paintUsage(); } }, o[1]));
		});
		var list = [];
		if (this.uRange === 'm') {
			Object.keys(months).sort().slice(-12).forEach(function(k) {
				var m = k.split('-');
				list.push({ k: k, label: MON[+m[1] - 1] + ' ' + m[0].slice(2), v: months[k].rx + months[k].tx, month: k });
			});
			if (!list.length) list.push({ k: key(now).slice(0, 7), label: MON[now.getMonth()], v: 0, month: key(now).slice(0, 7) });
		} else {
			var n = this.uRange === 'd7' ? 7 : 30;
			for (var i = n - 1; i >= 0; i--) {
				var d = new Date(now.getFullYear(), now.getMonth(), now.getDate() - i), k2 = key(d), x = days[k2];
				list.push({ k: k2, label: dm(d), v: x ? x.rx + x.tx : 0 });
			}
		}
		if (!this.uSel || !list.some(function(x) { return x.k === self.uSel; })) this.uSel = list[list.length - 1].k;
		var max = 1;
		list.forEach(function(x) { max = Math.max(max, x.v); });
		r.uBars.innerHTML = '';
		list.forEach(function(x) {
			r.uBars.appendChild(E('button', { 'type': 'button', 'class': 'tt-bar' + (x.k === self.uSel ? ' sel' : ''), 'title': x.label + ' · ' + fmtBytes(x.v), 'aria-label': x.label + ' ' + fmtBytes(x.v),
				'click': function() { self.uSel = x.k; self.paintUsage(); } }, E('i', { 'style': 'height:' + Math.max(x.v ? 3 : 1, Math.round(x.v / max * 100)) + '%' })));
		});
		r.uAxis.innerHTML = '';
		var ticks = [];
		[ 0, .25, .5, .75, 1 ].forEach(function(f) { var i = Math.round(f * (list.length - 1)); if (ticks.indexOf(i) < 0) ticks.push(i); });
		ticks.forEach(function(i) { r.uAxis.appendChild(E('span', {}, list[i].label)); });
		r.uGrid.innerHTML = '';
		if (max > 1) [ 1, .5 ].forEach(function(f) { r.uGrid.appendChild(E('span', { 'style': 'top:' + ((1 - f) * 100) + '%' }, fmtBytes(max * f))); });

		var sel = list.filter(function(x) { return x.k === self.uSel; })[0];
		var agg = { profiles: {}, devices: {} };
		Object.keys(days).forEach(function(k) {
			if (sel.month ? k.indexOf(sel.month) !== 0 : k !== sel.k) return;
			[ 'profiles', 'devices' ].forEach(function(t) {
				var src = days[k][t] || {};
				Object.keys(src).forEach(function(id) {
					var a = agg[t][id] = agg[t][id] || { name: src[id].name, mac: src[id].mac, rx: 0, tx: 0 };
					a.rx += src[id].rx; a.tx += src[id].tx;
					if (src[id].name) a.name = src[id].name;
				});
			});
		});
		var title = sel.label + ' · ' + fmtBytes(sel.v);
		r.uTitle.innerHTML = '';
		r.uTitle.appendChild(E('strong', {}, title));
		r.uTitle.appendChild(E('span', { 'class': 'tt-muted' }, list.length > 1 ? ' · click a bar for another ' + (sel.month ? 'month' : 'day') : ''));
		var listBox = function(box, head, obj, isDev) {
			box.innerHTML = '';
			box.appendChild(E('h4', {}, head));
			var ids = Object.keys(obj).sort(function(a, b) { return (obj[b].rx + obj[b].tx) - (obj[a].rx + obj[a].tx); });
			if (!ids.length) { box.appendChild(E('em', { 'class': 'tt-muted' }, isDev ? (self.get('net_mode', 'tun') === 'tun' ? 'No device traffic recorded.' : 'Needs TUN mode.') : 'No traffic.')); return; }
			var tot = 0;
			ids.forEach(function(id) { tot += obj[id].rx + obj[id].tx; });
			var TOP = 8, all = !!(self.uAll && self.uAll[head]);
			var rows = all ? E('div', { 'class': 'tt-uscroll' }) : box;
			(all ? ids : ids.slice(0, TOP)).forEach(function(id) {
				var o = obj[id], v = o.rx + o.tx;
				var nm = isDev ? (o.name || id) : (o.name || (uci.get(CONF, id) || {}).name || id);
				rows.appendChild(E('div', { 'class': 'tt-urow' }, [
					E('div', { 'class': 'tt-urt' }, [ E('span', {}, [ E('strong', {}, nm), isDev && o.name ? E('span', { 'class': 'tt-mono tt-muted' }, ' ' + id) : '' ]), E('span', { 'class': 'tt-mono' }, fmtBytes(v)) ]),
					E('div', { 'class': 'tt-qbar' }, E('i', { 'style': 'width:' + Math.round(v / tot * 100) + '%' })),
					E('div', { 'class': 'tt-ss' }, '↓ ' + fmtBytes(o.rx) + ' · ↑ ' + fmtBytes(o.tx))
				]));
			});
			if (all) box.appendChild(rows);
			if (ids.length <= TOP) return;
			var rest = 0;
			ids.slice(TOP).forEach(function(id) { rest += obj[id].rx + obj[id].tx; });
			box.appendChild(E('div', { 'class': 'tt-umore' }, [
				all ? E('span', { 'class': 'tt-muted' }, ids.length + ' in total')
					: E('span', { 'class': 'tt-muted' }, (ids.length - TOP) + ' more · ' + fmtBytes(rest)),
				E('button', { 'type': 'button', 'class': 'btn cbi-button cbi-button-neutral', 'click': function() {
					self.uAll = self.uAll || {};
					self.uAll[head] = !all;
					self.paintUsage();
				} }, all ? 'Show less' : 'Show all (' + ids.length + ')')
			]));
		};
		listBox(r.uProf, 'By account', agg.profiles, false);
		listBox(r.uDev, 'By device', agg.devices, true);
	},

	renderSettings: function() {
		var self = this;
		var SUBS = [
			[ 'general', 'General', 'Start, reconnect, reminders' ],
			[ 'changeip', 'Change IP', 'Modems, IP ranges' ],
			[ 'network', 'Network', 'TUN, SOCKS, DNS, bypass' ],
			[ 'rules', 'Rules', 'Direct, tunnel or block by site' ],
			[ 'schedule', 'Schedule', 'Switch account, mode or tunnel on/off by time' ],
			[ 'telegram', 'Telegram', 'Bot, alerts, remote control' ],
			[ 'zash', 'Zashboard', 'Clash API, live dashboard' ],
			[ 'look', 'Appearance', 'Banner' ],
			[ 'about', 'About & update', 'Version, update, credits' ]
		];
		if (!SUBS.some(function(x) { return x[0] === self.sub; })) this.sub = 'general';
		this.snap = JSON.stringify(uci.get(CONF, 'main') || {});
		this.snapSets = this.setsKey();
		this.snapGroups = this.groupsKey();
		var nav = E('div', { 'class': 'tt-subnav', 'role': 'tablist', 'aria-label': 'Settings sections' });
		var body = E('div');
		var paint = function() {
			nav.innerHTML = '';
			SUBS.forEach(function(x) {
				nav.appendChild(E('button', { 'type': 'button', 'role': 'tab', 'aria-selected': x[0] === self.sub ? 'true' : 'false', 'class': 'tt-subtab' + (x[0] === self.sub ? ' on' : ''),
					'click': function() { self.sub = x[0]; self.ipEdit = null; paint(); } }, [ E('strong', {}, x[1]), E('span', { 'class': 'tt-ss' }, x[2]) ]));
			});
			body.innerHTML = '';
			self.settingsBody(self.sub).forEach(function(k) { if (k) body.appendChild(k); });
		};
		paint();
		return [ trows([ E('div', { 'class': 'tt-row tt-setrow' }, [ E('div', { 'class': 'tt-rl' }, [ E('h3', {}, 'Settings'), nav ]), E('div', { 'class': 'tt-rr tt-setbody' }, [ body ]) ]) ]) ];
	},

	groupsKey: function() {
		return JSON.stringify(uci.sections(CONF, 'group').map(function(s) { return [ s['.name'], s.name, s.type, s.member, s.fail, s.now ]; }));
	},

	setsKey: function() {
		return JSON.stringify(uci.sections(CONF, 'ruleset').map(function(s) { return [ s['.name'], s.name, s.url ]; }));
	},

	applySettings: function(btn) {
		var self = this, before = {}, after = uci.get(CONF, 'main') || {};
		try { before = JSON.parse(this.snap || '{}'); } catch (e) {}
		var changed = RESTART_KEYS.filter(function(k) { return JSON.stringify(before[k]) !== JSON.stringify(after[k]); });
		var setsChanged = this.setsKey() !== this.snapSets;
		var groupsChanged = this.groupsKey() !== this.snapGroups || [ 'routing', 'global_use' ].some(function(k) { return before[k] !== after[k]; });
		if (setsChanged) changed.push('ruleset');
		var rulesTouched = setsChanged || changed.some(function(k) { return k === 'rule' || k === 'rules'; });
		if (btn) btn.disabled = true;
		return this.commit(false).then(function(ok) {
			if (!ok) return null;
			self.snap = JSON.stringify(uci.get(CONF, 'main') || {});
			self.snapSets = self.setsKey();
			self.snapGroups = self.groupsKey();
			if (rulesTouched) return ctl([ 'ruleset-prune' ]).then(function() { return ctl([ 'ruleset-update' ]); }).then(function() {
				if (self.refs.rulesPaint) setTimeout(function() { self.loadRulesState().then(self.refs.rulesPaint); }, 5000);
				return ctlJSON([ 'status' ]);
			});
			return ctlJSON([ 'status' ]);
		}).then(function(st) {
			if (st === null) return;
			var live = st && st.state && st.state !== 'stopped';
			if (live && changed.length) {
				ui.addNotification(null, E('p', 'Saved. Restarting the tunnel so the new network settings take effect…'), 'info');
				return ctl([ 'restart' ]).then(function() { setTimeout(function() { self.refresh(); }, 800); });
			}
			if (live) ctl([ groupsChanged ? 'rules-reload' : 'reload' ]);
			ui.addNotification(null, E('p', 'Saved and applied.'), 'info');
		}).finally(function() { if (btn) btn.disabled = false; });
	},

	settingsBody: function(sub) {
		var self = this;
		var g = function(o, d) { return self.get(o, d); };
		var txt = function(o, d, attrs) { return textInput(g(o, d), function(v) { self.set(o, v); }, attrs); };
		var sel = function(o, d, opts) {
			var cur = g(o, d);
			if (!opts.some(function(x) { return x[0] === cur; })) opts = opts.concat([ [ cur, cur ] ]);
			return select(cur, opts, function(v) { self.set(o, v); });
		};
		var flag = function(o, d) { return checkbox(g(o, d) === '1', function(v) { self.set(o, v ? '1' : '0'); }); };
		var foot = E('div', { 'class': 'cbi-page-actions tt-pgact' }, [
			button('Save & Apply', 'apply', function(ev) { self.applySettings(ev.currentTarget); }), ' ',
			button('Reset', 'reset', function() { uci.unload(CONF); uci.load(CONF).then(function() { self.show('settings'); }); })
		]);
		if (sub === 'about') return this.renderAbout();
		if (sub === 'zash') return [ this.renderZash(), foot ];
		if (sub === 'telegram') return this.renderTelegram();
		if (sub === 'schedule') return this.renderSchedule();
		if (sub === 'rules') return this.renderRules();
		if (sub === 'changeip') return [ this.renderChangeIP(), foot ];
		if (sub === 'look') {
			var cur = bannerKey(g('banner', 'tomato'));
			if (cur === 'default') cur = 'tomato';
			var grid = E('div', { 'class': 'tt-bgrid', 'role': 'radiogroup', 'aria-label': 'Banner' });
			var prev = E('div');
			var own = null;
			var probe = function() {
				var im = new Image();
				im.onload = function() { own = im.src; paintB(); };
				im.onerror = function() { own = null; if (cur === 'custom') { cur = 'tomato'; self.set('banner', cur); } paintB(); };
				im.src = '/luci-static/tomato-tunnel/banner.img?' + Date.now();
			};
			var upload = function() { return self.uploadBanner().then(function() { cur = self.get('banner', cur); probe(); }); };
			var paintB = function() {
				grid.innerHTML = '';
				BANNERS.map(function(b) { return [ b[0], b[1], raw(b[2] + bannerMid(b[0])) ]; }).concat([
					[ 'custom', 'Your own image', own ? E('img', { 'src': own, 'alt': '' }) : E('div', { 'class': 'tt-bph' }, 'Upload…') ],
					[ 'none', 'No banner', E('div', { 'class': 'tt-bph' }, '—') ]
				]).forEach(function(b) {
					var kids = [ E('div', { 'class': 'tt-bthumb' }, b[2]), E('span', {}, [ b[0] === cur ? '● ' : '', b[1], b[0] === 'tomato' ? ' (default)' : '' ]) ];
					var opt = E('div', { 'role': 'radio', 'tabindex': '0', 'aria-checked': b[0] === cur ? 'true' : 'false', 'class': 'tt-bopt' + (b[0] === cur ? ' on' : ''),
						'click': function(ev) {
							if (ev.target.closest('.tt-bown')) return;
							if (b[0] === 'custom' && !own) return upload();
							cur = b[0]; self.set('banner', cur); paintB();
						},
						'keydown': function(ev) { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); ev.currentTarget.click(); } } }, kids);
					if (b[0] === 'custom' && own)
						opt.appendChild(E('div', { 'class': 'tt-bown' }, [
							button('Change…', 'neutral', function() { upload(); }),
							button('Remove', 'remove', function() {
								ctl([ 'banner-clear' ]).then(function() {
									own = null;
									if (cur === 'custom') { cur = 'tomato'; self.set('banner', cur); }
									return self.commit('Banner removed.');
								}).then(paintB);
							})
						]));
					grid.appendChild(opt);
				});
				prev.innerHTML = '';
				var bb = self.renderBanner();
				bb.querySelector('h2').removeAttribute('name');
				prev.appendChild(bb);
				self.bannerEl.innerHTML = '';
				self.bannerEl.appendChild(self.renderBanner());
			};
			paintB();
			probe();
			return [ section('Appearance', [
				E('div', { 'class': 'cbi-value-description', 'style': 'margin:0 0 .8em' }, 'Dashboard banner. Own image: JPG/PNG/WebP, ~1200×200, max 500 KB.'),
				grid,
				E('h4', {}, 'Preview'),
				prev
			], 'Only changes the look of this page.'), foot ];
		}
		if (sub === 'network') {
			var ifOpts = [ [ '', 'Auto (system route)' ] ].concat(this.ifaces.map(function(i) { return [ i, i ]; }));
			var bypass = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'rows': '4', 'spellcheck': 'false', 'input': function(ev) {
				var lines = ev.target.value.split('\n').map(function(l) { return l.split('#')[0].trim(); }).filter(function(l) { return l; });
				uci.set(CONF, 'main', 'bypass', lines.length ? lines : null);
			} }, (uci.get(CONF, 'main', 'bypass') || []).join('\n'));
			return [ section('Network', [
				row('Traffic mode', sel('net_mode', 'tun', [ [ 'tun', 'TUN (recommended) · TCP + UDP' ], [ 'redirect', 'TCP redirect (nftables / iptables)' ], [ 'socks', 'SOCKS5 only (for OpenClash / PassWall)' ] ]),
					'TUN: whole LAN. SOCKS5: no routing changes.'),
				row('SOCKS5 port', txt('socks_port', '1080', { 'inputmode': 'numeric' })),
				row('SOCKS5 listen', sel('socks_listen', '127.0.0.1', [ [ '127.0.0.1', '127.0.0.1 (router only)' ], [ '0.0.0.0', 'All interfaces (LAN)' ] ])),
				row('Outgoing interface', sel('wan_iface', '', ifOpts), 'e.g. wwan0. Auto = normal routing.'),
				row('DNS through the tunnel', sel('dns_mode', 'tunnel', [ [ 'tunnel', 'Yes · DNS over TCP through the tunnel' ], [ 'off', 'No (use ISP DNS)' ] ])),
				row('DNS server', txt('dns_server', '1.1.1.1'), 'Asked from the server side.'),
				row('Manage dnsmasq', flag('manage_dnsmasq', '1'), 'Restored on Stop.'),
				row('Router traffic through the tunnel', flag('router_self', '1'), 'Speedtest, opkg and curl on the router use the tunnel too. DNS, NTP, ping and Tomato Tunnel itself stay direct.'),
				row('Direct IPs / devices', bypass, 'One IP, CIDR or device per line skips the tunnel.'),
				row('Tailscale', sel('tailscale', 'auto', [ [ 'auto', 'Through the tunnel (auto)' ], [ '0', 'Off · direct' ] ]), 'TUN only. Auto: login, relays and exit node use the tunnel. Off: Tailscale uses the WAN, LAN still reaches the tailnet.'),
				row('Direct sites, Indonesian IPs, ad blocking', E('a', { 'href': '#', 'click': function(ev) { ev.preventDefault(); self.sub = 'rules'; self.show('settings'); } }, 'Moved to Settings › Rules'), 'Your old settings were copied there on update.'),
				row('SSH compatibility', sel('ssh_compat', 'auto', [ [ 'auto', 'Auto (recommended)' ], [ 'legacy', 'Legacy (old Dropbear first)' ], [ 'modern', 'Modern only' ] ]),
					'Old Dropbear is handled automatically.')
			], 'How the LAN uses the tunnel.'), foot ];
		}
		return [ section('General', [
			row('Start on boot', flag('autostart', '0'), 'Connect when the router starts.'),
			row('Profile selection', sel('policy', self.policy(), [ [ 'manual', 'Manual · stay on the chosen profile' ], [ 'fallback', 'Fallback · next profile when one fails' ], [ 'auto', 'Auto · move to the fastest profile' ], [ 'balance', 'Balance · several accounts at once, speed added up' ] ]), 'Also on the Dashboard.'),
			row('Fallback: go back to the chosen account', flag('fallback_return', '1'), 'Retry the chosen account every 5 min, switch back when it works.'),
			row('Block QUIC (UDP 443)', sel('block_quic', 'auto', [ [ 'auto', 'Auto (recommended)' ], [ '1', 'On' ], [ '0', 'Off' ] ]), 'Auto: on, except ZiVPN. Steadier YouTube; games untouched.'),
			row('Balance: same account per site', flag('balance_sticky', '0'), 'Keeps each site on one account (banks, games).'),
			row('Warn before expiry', sel('expiry_warn', '3', [ [ '1', '1 day' ], [ '3', '3 days' ], [ '7', '7 days' ] ]), 'Expired profiles are skipped.'),
			row('Connection check URL', txt('check_url', 'http://cp.cloudflare.com/generate_204', { 'spellcheck': 'false' })),
			row('Unified delay', flag('unified_delay', '1'), 'Ping without handshakes.'),
			row('Check every (seconds)', txt('check_interval', '10', { 'inputmode': 'numeric' })),
			row('Failures before reconnect', txt('check_fail', '3', { 'inputmode': 'numeric' })),
			row('Parallel SSH sessions', sel('sessions', '1', [ [ '1', '1 (normal)' ], [ '2', '2' ], [ '3', '3' ], [ '4', '4' ] ]))
		], 'The basics.'), foot ];
	},

	renderTelegram: function() {
		var self = this, box = E('div');
		if (!uci.get(CONF, 'bot')) {
			uci.add(CONF, 'bot', 'bot');
			uci.set(CONF, 'bot', 'enabled', '0');
		}
		var bg = function(o, d) { var v = uci.get(CONF, 'bot', o); return (v == null || v === '') ? d : v; };
		var bs = function(o, v) { uci.set(CONF, 'bot', o, v); };
		var bflag = function(o, d) { return checkbox(bg(o, d) === '1', function(v) { bs(o, v ? '1' : '0'); }); };
		var bsel = function(o, d, opts) { return select(bg(o, d), opts, function(v) { bs(o, v); }); };
		var stLine = E('span', { 'class': 'tt-muted' }, 'Checking…');
		var bot = { state: 'stopped' };
		var paintSt = function() {
			var t = { online: 'Running · connected to Telegram', offline: 'Running · cannot reach Telegram yet', bad_token: 'The token was rejected by Telegram', stopped: 'Stopped' }[bot.state] || bot.state;
			stLine.textContent = t + (bot.username ? ' · @' + bot.username : '');
			stLine.className = bot.state === 'online' ? 'tt-ok' : (bot.state === 'stopped' ? 'tt-muted' : 'tt-warnc');
		};
		var loadSt = function() { return ctlJSON([ 'bot-status' ]).then(function(r) { bot = r || { state: 'stopped' }; paintSt(); }); };
		loadSt();
		var tok = textInput(bg('token', ''), function(v) { bs('token', v.trim()); }, { 'type': 'password', 'autocomplete': 'new-password', 'spellcheck': 'false', 'placeholder': '123456789:AA…', 'class': 'cbi-input-text tt-mono' });
		var tokRow = E('div', { 'class': 'tt-inline' }, [ tok, button('Show', 'neutral', function(ev) { var sh = tok.type === 'password'; tok.type = sh ? 'text' : 'password'; ev.currentTarget.textContent = sh ? 'Hide' : 'Show'; }) ]);
		var admBox = E('div');
		var paintAdm = function() {
			admBox.innerHTML = '';
			var list = uci.get(CONF, 'bot', 'admin') || [];
			if (!Array.isArray(list)) list = [ list ];
			if (!list.length) { admBox.appendChild(E('em', { 'class': 'tt-muted' }, 'No admin yet. Make a pairing code below.')); return; }
			admBox.appendChild(table([ 'Telegram ID', 'Name', '' ], list.map(function(a) {
				var i = a.indexOf(':'), id = i < 0 ? a : a.slice(0, i), nm = i < 0 ? '' : a.slice(i + 1);
				return [ E('span', { 'class': 'tt-mono' }, id), nm || '-', button('Remove', 'remove', function() {
					var rest = (uci.get(CONF, 'bot', 'admin') || []).filter(function(x) { return x !== a; });
					uci.set(CONF, 'bot', 'admin', rest.length ? rest : null);
					self.commit('Admin removed.').then(function(ok) { if (ok) ctl([ 'bot-restart' ]); paintAdm(); });
				}) ];
			})));
		};
		paintAdm();
		var codeBox = E('div', { 'class': 'cbi-value-description' }, 'New code, then send /pair <code> to the bot (5 min).');
		var pairBtn = button('New code', 'action', function(ev) {
			var b = ev.currentTarget;
			b.disabled = true;
			ctl([ 'bot-pair' ]).then(function(out) {
				var c = (out || '').trim();
				codeBox.innerHTML = '';
				if (!/^\d{6}$/.test(c)) { codeBox.appendChild(E('span', {}, 'Could not make a code: ' + c)); return; }
				codeBox.appendChild(E('div', { 'class': 'tt-pair' }, c));
				codeBox.appendChild(E('div', {}, [ 'Send ', E('code', {}, '/pair ' + c), ' to ' + (bot.username ? '@' + bot.username : 'your bot') + ' within 5 minutes. The code works once.' ]));
				var t0 = Date.now(), tick = setInterval(function() {
					if (Date.now() - t0 > 300000 || !document.body.contains(codeBox)) { clearInterval(tick); return; }
					callGetOpt(CONF, 'bot', 'admin').then(function(v) {
						var n = v == null ? 0 : (Array.isArray(v) ? v.length : 1);
						if (n === self._admN) return;
						clearInterval(tick);
						self._admN = n;
						return uci.save().then(reloadConf).then(function() {
							paintAdm(); codeBox.innerHTML = ''; codeBox.appendChild(E('span', { 'class': 'tt-ok' }, 'Paired. The new admin is in the list above.'));
						});
					}).catch(function() {});
				}, 4000);
			}).finally(function() { b.disabled = false; });
		});
		self._admN = (function(v) { return v == null ? 0 : (Array.isArray(v) ? v.length : 1); })(uci.get(CONF, 'bot', 'admin'));
		var N = [ [ 'down', 'Tunnel down / back up', '1' ], [ 'switch', 'Profile switched (Fallback / Auto)', '1' ], [ 'login', 'Login failed', '1' ], [ 'expiry', 'Account expires soon', '1' ],
			[ 'ip', 'Public IP changed', '1' ], [ 'boot', 'Router started', '1' ], [ 'device', 'New device joined', '0' ], [ 'update', 'Update available', '1' ] ];
		var A = [ [ 'control', 'Start / stop / switch profile' ], [ 'changeip', 'Change IP' ], [ 'accounts', 'Add / edit / delete accounts' ], [ 'update', 'Install updates' ], [ 'restore', 'Restore backup' ], [ 'reboot', 'Reboot router' ] ];
		var hours = [ [ '-1', 'Off' ] ];
		[ 0, 6, 7, 8, 12, 18, 21 ].forEach(function(h) { hours.push([ String(h), ('0' + h).slice(-2) + ':00' ]); });
		var hasPair = !!bg('token', '');
		box.appendChild(section('Telegram bot', [
			row('Enable bot', bflag('enabled', '0')),
			row('Status', stLine),
			row('Bot token', tokRow, 'From @BotFather.'),
			row('Language', bsel('lang', 'en', [ [ 'en', 'English' ], [ 'id', 'Bahasa Indonesia' ] ])),
			row('Connect via', bsel('route', 'auto', [ [ 'auto', 'Auto (WAN first, then tunnel)' ], [ 'wan', 'WAN only' ], [ 'tunnel', 'Tunnel only' ] ]), 'Auto keeps alerts working when the tunnel is off.')
		], 'Control and alerts from Telegram. Works while the tunnel is off.'));
		box.appendChild(section('Admins', [
			admBox,
			row('Pair new admin', E('div', {}, [ pairBtn, codeBox ]), hasPair ? null : 'Save a token and enable the bot first.')
		], 'Only paired accounts can use the bot.'));
		box.appendChild(section('Notifications', N.map(function(n) { return row(n[1], bflag('n_' + n[0], n[2])); }).concat([
			row('Alert after down for', bsel('down_after', '30', [ [ '15', '15 seconds' ], [ '30', '30 seconds' ], [ '60', '1 minute' ], [ '300', '5 minutes' ] ]), 'Short drops are not reported.'),
			row('Daily report', bsel('report_hour', '0', hours), 'Usage of the previous day.')
		])));
		box.appendChild(section('Allowed actions', A.map(function(a) { return row(a[1], bflag('a_' + a[0], '1')); }), 'Turn off what the bot may not do.'));
		box.appendChild(E('div', { 'class': 'cbi-page-actions tt-pgact' }, [
			button('Send test message', 'neutral', function(ev) {
				var b = ev.currentTarget; b.disabled = true;
				ctl([ 'bot-test' ]).then(function(r) { ui.addNotification(null, E('p', (r || '').trim() === 'sent' ? 'Test message sent to every admin.' : 'The bot is not running. Save & Apply first.'), 'info'); }).finally(function() { b.disabled = false; });
			}), ' ',
			button('Save & Apply', 'apply', function(ev) {
				var b = ev.currentTarget; b.disabled = true;
				self.commit(false).then(function(ok) { if (!ok) return; return ctl([ 'bot-restart' ]).then(function() {
					ui.addNotification(null, E('p', bg('enabled', '0') === '1' ? 'Saved. The bot is restarting.' : 'Saved. The bot is off.'), 'info');
					setTimeout(loadSt, 4000);
				}); }).finally(function() { b.disabled = false; });
			}), ' ',
			button('Reset', 'reset', function() { uci.unload(CONF); uci.load(CONF).then(function() { self.show('settings'); }); })
		]));
		return [ box ];
	},

	modemRef: function(sid) {
		var self = this, main = sid === 'main';
		var key = function(o) { return main && o === 'name' ? 'ip_name' : o; };
		return {
			sid: sid, main: main,
			get: function(o, d) {
				var v = uci.get(CONF, sid, key(o));
				if (main && o === 'ip_method' && (v == null || v === '') && self.get('restart_modem', '0') === '1') v = 'iface';
				return (v == null || v === '') ? d : v;
			},
			set: function(o, v) { uci.set(CONF, sid, key(o), v); },
			name: function() { return this.get('name', main ? 'Modem 1' : sid); }
		};
	},

	modems: function() {
		var self = this, out = [];
		var m = this.modemRef('main');
		if (m.get('ip_method', 'none') !== 'none') out.push(m);
		(uci.sections(CONF, 'modem') || []).forEach(function(s) {
			var x = self.modemRef(s['.name']);
			if (x.get('ip_method', 'none') !== 'none') out.push(x);
		});
		return out;
	},

	renderChangeIP: function() {
		var self = this, box = E('div');
		var paint = function() {
			box.innerHTML = '';
			if (self.ipEdit) { box.appendChild(self.renderModemEdit(self.modemRef(self.ipEdit), paint)); return; }
			var ms = self.modems(), st = self.st || {};
			var live = {};
			(st.modems || []).forEach(function(x) { live[x.id] = x; });
			var add = button('+ Add modem', 'add', function() {
				var main = self.modemRef('main');
				if (main.get('ip_method', 'none') === 'none') {
					main.set('ip_method', 'iface');
					self.ipEdit = 'main';
				} else {
					var sid = 'modem_' + Date.now().toString(36);
					uci.add(CONF, 'modem', sid);
					uci.set(CONF, sid, 'name', 'Modem ' + (ms.length + 1));
					uci.set(CONF, sid, 'ip_method', 'iface');
					self.ipEdit = sid;
				}
				paint();
			});
			var list;
			if (!ms.length) {
				list = E('div', { 'class': 'tt-mempty' }, [ E('p', {}, 'No modem yet.') ]);
			} else {
				list = E('div', { 'class': 'tt-plist tt-mlist' }, ms.map(function(m) {
					var x = live[m.sid] || {}, pre = self.rangeList(m.get('ip_prefix', ''));
					var ip = x.ip ? x.ip : '—';
					return E('div', { 'class': 'tt-pi tt-mi' }, [
						E('div', { 'class': 'tt-mn' }, [
							E('strong', {}, m.name()),
							E('span', { 'class': 'tt-ss' }, METHOD_NAMES[m.get('ip_method', 'none')] + (m.get('ip_iface', '') ? ' · ' + m.get('ip_iface', '') : '')),
							x.tunnel ? E('span', { 'class': 'tt-mtag' }, 'Tunnel uses this') : '',
							x.next ? E('span', { 'class': 'tt-ss' }, 'Next change ' + new Date(x.next * 1000).toTimeString().slice(0, 5)) : ''
						]),
						E('div', { 'class': 'tt-mip' }, [
							E('span', { 'class': 'tt-mono' }, ip),
							E('span', { 'class': 'tt-ss' + (x.changing ? ' tt-warnc' : '') }, x.changing ? 'changing…' : (x.msg || ''))
						]),
						E('div', { 'class': 'tt-mr' }, pre.length ? pre.map(function(p) { return E('span', { 'class': 'tt-chip tt-mono' }, p.to ? p.from + ' – ' + p.to : p.from); }) : E('span', { 'class': 'tt-ss' }, 'Any new IP')),
						E('div', { 'class': 'tt-pb' }, [
							button(x.changing ? 'Changing…' : 'Change IP', 'action', function(ev) { self.changeIP(ev.currentTarget, m.sid, m.name()); }),
							button('Edit', 'edit', function() { self.ipEdit = m.sid; paint(); }),
							button('Delete', 'remove', function() {
								if (!confirm('Delete ' + m.name() + '?')) return;
								if (m.main) m.set('ip_method', 'none'), self.set('restart_modem', '0');
								else uci.remove(CONF, m.sid);
								self.commit('Modem deleted.').then(paint);
							})
						])
					]);
				}));
			}
			var g = function(o, d) { return self.get(o, d); };
			var flag = function(o, d) { return checkbox(g(o, d) === '1', function(v) { self.set(o, v ? '1' : '0'); }); };
			var rows = [
				row('After failed connects', flag('ip_after_fails', g('restart_modem', '0') === '1' ? '1' : '0'), 'After several failed connects.'),
				row('Failed connects', textInput(g('ip_after_n', '3'), function(v) { self.set('ip_after_n', v.trim()); }, { 'inputmode': 'numeric' }))
			];
			if (ms.length > 1) {
				var opts = [ [ 'auto', 'Auto: the one the tunnel goes out on' ], [ 'all', 'All modems, one after another' ] ].concat(ms.map(function(m) { return [ m.sid, m.name() ]; }));
				rows.push(row('Which modem', select(g('ip_target', 'auto'), opts, function(v) { self.set('ip_target', v); }), 'Auto = the modem the tunnel uses.'));
			}
			rows.push(row('Buttons on the Dashboard', flag('ip_button', '1'), ms.length > 1 ? 'One button per modem.' : null));
			box.appendChild(E('div', { 'class': 'cbi-section' }, [
				E('div', { 'class': 'tt-sechead' }, [ E('h3', {}, 'Modems'), add ]),
				E('div', { 'class': 'cbi-section-descr' }, 'Method, interface and IP ranges per modem.'),
				E('div', { 'class': 'cbi-section-node' }, [ list ])
			]));
			if (ms.length) box.appendChild(section('When to change automatically', rows));
		};
		uci.load('network').then(paint, paint);
		return box;
	},

	rangeList: function(s) {
		return (s || '').replace(/\s*-\s*/g, '-').split(/[,;\s]+/).filter(function(x) { return x; }).map(function(x) {
			var i = x.indexOf('-');
			return i > 0 ? { from: x.slice(0, i), to: x.slice(i + 1) } : { from: x, to: '' };
		});
	},

	renderModemEdit: function(m, back) {
		var self = this, box = E('div');
		var det = self.ipDetect || {};
		var paint = function() {
			box.innerHTML = '';
			var method = m.get('ip_method', 'iface');
			var txt = function(o, d, attrs) { return textInput(m.get(o, d), function(v) { m.set(o, v.trim()); }, attrs); };
			var M = [ [ 'iface', 'Restart interface' ], [ 'at', 'Airplane mode (AT command)' ], [ 'mm', 'ModemManager' ], [ 'hilink', 'HiLink / Orbit modem' ], [ 'adb', 'Android phone (ADB)' ] ];
			var HINT = {
				iface: 'ifdown/ifup the WAN. Most RNDIS/QMI modems.',
				at: 'AT commands: radio off, then on.',
				mm: 'mmcli off/on. Needs modemmanager.',
				hilink: 'Network scan via the modem web API: the modem leaves the network and joins again.',
				adb: 'Phone airplane mode via adb (USB debugging).'
			};
			var rows = [ row('Name', txt('name', m.name())), row('Method', select(method, M, function(v) {
				m.set('ip_method', v);
				if (m.main && self.get('restart_modem', '0') === '1') { self.set('restart_modem', '0'); self.set('ip_after_fails', '1'); }
				paint();
			}), HINT[method]) ];
			var ifOpts = [ [ '', '—' ] ];
			(uci.sections('network', 'interface') || []).forEach(function(i) { if (i['.name'] !== 'loopback' && i['.name'] !== 'lan') ifOpts.push([ i['.name'], ifLabel(i) ]); });
			var defIf = (method === 'hilink' || method === 'adb') ? '' : 'wwan';
			var curIf = m.get('ip_iface', m.main ? self.get('modem_iface', defIf) : defIf);
			if (!ifOpts.some(function(o) { return o[0] === curIf; })) ifOpts.push([ curIf, curIf ]);
			var ifSel = select(curIf, ifOpts, function(v) { m.set('ip_iface', v); });
			if (method === 'iface') rows.push(row('Interface', ifSel, 'Name in Network › Interfaces.'));
			if (method === 'at') {
				var ports = (det.at || []).map(function(p) { return [ p.dev, p.dev + (p.ok ? ' · OK' + (p.model ? ' (' + p.model + ')' : '') : ' · no answer') ]; });
				var curP = m.get('at_port', '/dev/ttyUSB2');
				if (!ports.some(function(o) { return o[0] === curP; })) ports.unshift([ curP, curP ]);
				rows.push(row('AT port', E('div', { 'class': 'tt-inline' }, [ select(curP, ports, function(v) { m.set('at_port', v); }),
					button('Detect', 'neutral', function(ev) { self.detectIP(ev.currentTarget, function() { det = self.ipDetect || {}; paint(); }); }) ]), det.at && !det.at.length ? 'No serial ports found (/dev/ttyUSB*, /dev/ttyACM*).' : null));
				rows.push(row('Radio off command', txt('at_off', 'AT+CFUN=4', { 'class': 'cbi-input-text tt-mono' })));
				rows.push(row('Radio on command', txt('at_on', 'AT+CFUN=1', { 'class': 'cbi-input-text tt-mono' })));
				rows.push(row('Interface', ifSel, 'Brought up again after the radio is back.'));
			}
			if (method === 'mm') {
				var mms = (det.mm || []).map(function(x) { return [ x.index, x.index + ' · ' + x.name ]; });
				var curM = m.get('mm_modem', '0');
				if (!mms.some(function(o) { return o[0] === curM; })) mms.unshift([ curM, curM ]);
				rows.push(row('Modem', E('div', { 'class': 'tt-inline' }, [ select(curM, mms, function(v) { m.set('mm_modem', v); }),
					button('Detect', 'neutral', function(ev) { self.detectIP(ev.currentTarget, function() { det = self.ipDetect || {}; paint(); }); }) ]), det.mm_error || null));
				rows.push(row('Interface', ifSel, 'Brought up after the modem is on.'));
			}
			if (method === 'hilink') {
				rows.push(row('Modem address', txt('hilink_addr', '192.168.8.1')));
				rows.push(row('Modem username', txt('hilink_user', 'admin')));
				rows.push(row('Modem password', textInput(m.get('hilink_pass', ''), function(v) { m.set('hilink_pass', v); }, { 'type': 'password', 'autocomplete': 'new-password' }), 'HiLink / Orbit. Empty if no login.'));
				rows.push(row('Interface', ifSel, 'Router interface of this modem.'));
			}
			if (method === 'adb') {
				var ads = (det.adb || []).map(function(a) { return [ a.serial, a.serial + ' · ' + (a.model || '') + ' (' + a.state + ')' ]; });
				var curA = m.get('adb_serial', '');
				ads.unshift([ '', 'First phone found' ]);
				if (!ads.some(function(o) { return o[0] === curA; })) ads.push([ curA, curA ]);
				rows.push(row('Phone', E('div', { 'class': 'tt-inline' }, [ select(curA, ads, function(v) { m.set('adb_serial', v); }),
					button('Detect', 'neutral', function(ev) { self.detectIP(ev.currentTarget, function() { det = self.ipDetect || {}; paint(); }); }) ]), det.adb_error || null));
				rows.push(row('Interface', ifSel, 'Router interface of the phone.'));
			}
			if (method !== 'hilink') rows.push(row('Wait in between (seconds)', txt('ip_wait', '5', { 'inputmode': 'numeric' }), 'Off time, then up to 60 s for the new IP.'));
			var everyH = parseInt(m.get('ip_every_h', ''), 10);
			rows.push(row('Every (minutes)', textInput(m.get('ip_every_m', everyH > 0 ? String(everyH * 60) : '0'), function(v) { m.set('ip_every_m', v.trim()); uci.unset(CONF, m.sid, 'ip_every_h'); }, { 'inputmode': 'numeric' }), '0 = off. Up to 10080 (7 days). Runs while the tunnel is on.'));
			rows.push(row('Max tries', txt('ip_max_tries', '5', { 'inputmode': 'numeric' }), 'Tries to get an IP in the ranges below.'));

			box.appendChild(E('div', { 'class': 'cbi-section' }, [
				E('div', { 'class': 'tt-sechead' }, [ E('h3', {}, 'Edit modem: ' + m.name()), E('a', { 'href': '#settings', 'click': function(ev) { ev.preventDefault(); self.ipEdit = null; back(); } }, '← Modems') ]),
				E('div', { 'class': 'cbi-section-node' }, rows)
			]));
			box.appendChild(self.renderRanges(m));
			box.appendChild(E('div', { 'class': 'tt-actions' }, [
				button('Save & Change IP now', 'action', function(ev) {
					var b = ev.currentTarget;
					self.commit(false).then(function(ok) { if (ok) return self.changeIP(b, m.sid, m.name()); }).then(function() { b.disabled = false; });
				}),
				button('Back to modems', 'neutral', function() { self.ipEdit = null; back(); })
			]));
		};
		paint();
		return box;
	},

	renderRanges: function(m) {
		var self = this, rows = this.rangeList(m.get('ip_prefix', '')), node = E('div', { 'class': 'tt-ranges' });
		var save = function() {
			m.set('ip_prefix', rows.map(function(r) { var f = r.from.trim(), t = r.to.trim(); return f && t ? f + '-' + t : f; }).filter(function(x) { return x; }).join(', '));
		};
		var paint = function() {
			node.innerHTML = '';
			node.appendChild(E('div', { 'class': 'tt-rg tt-rgh' }, [ E('span', {}, 'From'), E('span', {}), E('span', {}, 'To'), E('span', {}, 'Means'), E('span', {}) ]));
			rows.forEach(function(r, i) {
				var means = E('span', { 'class': 'tt-ss tt-mono' });
				var upd = function() { var x = rangeMeans(r.from.trim(), r.to.trim()); means.textContent = x[1]; means.className = 'tt-ss ' + (x[0] ? 'tt-mono' : 'tt-errc'); };
				upd();
				node.appendChild(E('div', { 'class': 'tt-rg' }, [
					textInput(r.from, function(v) { r.from = v; upd(); save(); }, { 'class': 'cbi-input-text tt-mono', 'aria-label': 'Range ' + (i + 1) + ' from', 'placeholder': '10.0' }),
					E('span', { 'class': 'tt-muted' }, '–'),
					textInput(r.to, function(v) { r.to = v; upd(); save(); }, { 'class': 'cbi-input-text tt-mono', 'aria-label': 'Range ' + (i + 1) + ' to', 'placeholder': '10.19' }),
					means,
					button('×', 'remove', function() { rows.splice(i, 1); save(); paint(); })
				]));
			});
			if (!rows.length) node.appendChild(E('p', { 'class': 'tt-ss' }, 'No ranges: any new IP is fine.'));
			node.appendChild(E('div', { 'class': 'tt-actions' }, button('+ Add range', 'add', function() { rows.push({ from: '', to: '' }); paint(); })));
		};
		paint();
		return section('Keep trying until the IP is in', [ node ], 'e.g. 10.0 to 10.19, a prefix (114.12.) or CIDR. Empty = any.');
	},

	detectIP: function(btn, after) {
		var self = this;
		btn.disabled = true;
		return ctlJSON([ 'changeip-detect' ]).then(function(r) { self.ipDetect = r || {}; after(); });
	},

	uploadBanner: function() {
		var self = this;
		return ui.uploadFile('/tmp/tt-banner.upload').then(function() {
			return ctl([ 'banner-set' ]);
		}).then(function(out) {
			if ((out || '').trim() !== 'ok') throw new Error((out || 'upload failed').trim());
			self.set('banner', 'custom');
			self.bannerStamp = Date.now();
			return self.commit('Banner updated.');
		}).catch(function(e) {
			if (e && e.message) ui.addNotification(null, E('p', 'Banner: ' + e.message), 'warning');
		});
	},

	rulesList: function() {
		var v = uci.get(CONF, 'main', 'rule');
		return Array.isArray(v) ? v.slice() : (v ? [ v ] : []);
	},

	setRules: function(a) { uci.set(CONF, 'main', 'rule', a.length ? a : null); },

	ruleSetName: function(id) {
		if (id === 'builtin_ads') return 'Built-in ads';
		var n = uci.get(CONF, id, 'name');
		return n || id;
	},

	renderRules: function() {
		var self = this, g = function(o, d) { return self.get(o, d); };
		var defBox = E('div'), groupBox = E('div'), listBox = E('div'), setBox = E('div'), memNote = E('div', { 'class': 'tt-note' });
		var routeBox = E('div'), globalRow = E('div'), pauseBox = E('div'), dimmed = [];
		var paintRoute = function() {
			var r = self.routing(), cur = g('global_use', '@tunnel'), opts = self.globalTargets();
			if (!opts.some(function(o) { return o[0] === cur; })) opts.push([ cur, self.memberLabel(cur) + ' (missing)' ]);
			globalRow.innerHTML = '';
			globalRow.style.display = r === 'global' ? '' : 'none';
			globalRow.appendChild(row('Global uses', select(cur, opts, function(v) { self.set('global_use', v); paintRoute(); }), 'Tunnel, a group, one account, or Direct.'));
			pauseBox.innerHTML = '';
			if (r !== 'rule') {
				var nr = self.rulesList().length, ng = self.groupSecs().length;
				pauseBox.appendChild(E('div', { 'class': 'tt-pause' }, r === 'global'
					? [ 'Routing is ', E('strong', {}, 'Global'), ': everything goes to ', E('strong', {}, self.memberLabel(cur)), '. Blocked sites stay blocked. ', ng + (ng === 1 ? ' group' : ' groups') + ' and ' + nr + (nr === 1 ? ' rule are' : ' rules are') + ' kept and come back when you pick Rule.' ]
					: [ 'Routing is ', E('strong', {}, 'Direct'), ': everything skips the tunnel and leaves through the modem. Nothing is blocked. The tunnel stays connected.' ]));
			}
			dimmed.forEach(function(n) { n.classList.toggle('tt-dim', r !== 'rule'); });
		};
		var radios = [ [ 'rule', 'Rule', 'Sites follow the rule list and groups below.' ], [ 'global', 'Global', 'Everything goes to one place. Rules and groups are kept, just not used.' ],
			[ 'direct', 'Direct', 'Everything skips the tunnel and leaves through the modem. The tunnel stays connected.' ] ];
		routeBox.appendChild(E('div', { 'class': 'tt-route', 'role': 'radiogroup', 'aria-label': 'Routing' }, radios.map(function(o) {
			return E('label', {}, [ E('input', { 'type': 'radio', 'name': 'tt-routing', 'value': o[0], 'checked': self.routing() === o[0] ? '' : null,
				'change': function() { self.set('routing', o[0]); paintRoute(); } }), E('span', {}, [ E('strong', {}, o[1]), E('br'), E('span', { 'class': 'tt-muted' }, o[2]) ]) ]);
		})));
		var paintDef = function() {
			defBox.innerHTML = '';
			var cur = g('rules_default', 'tunnel');
			var opts = [ [ 'tunnel', 'Tunnel' ], [ 'direct', 'Direct' ], [ 'block', 'Block' ] ].concat(self.groupNames().map(function(n) { return [ n, n + ' (group)' ]; }));
			if (!opts.some(function(o) { return o[0] === cur; })) opts.push([ cur, cur + ' (missing)' ]);
			defBox.appendChild(select(cur, opts, function(v) { self.set('rules_default', v); self.paintRuleList(listBox); }));
		};
		var dim = function(n) { dimmed.push(n); n.classList.toggle('tt-dim', self.routing() !== 'rule'); return n; };
		var paint = function() { paintDef(); paintRoute(); self.paintGroups(groupBox); self.paintRuleList(listBox); self.paintRuleSets(setBox); self.paintRuleMem(memNote); };
		this.refs.rulesPaint = paint;
		this.loadRulesState().then(paint);
		paint();
		return [
			section('Rules', [
				row('Routing', routeBox, 'Also in Zashboard: Rule / Global / Direct at the top of Proxies.'),
				globalRow,
				row('When nothing matches', defBox, 'Rule only. Tunnel, Direct, Block or one of your groups.'),
				row('Blocked sites', select(g('rules_block', 'dns'), [ [ 'dns', 'Answer DNS with 0.0.0.0 (recommended)' ], [ 'conn', 'Drop the connection only' ] ], function(v) { self.set('rules_block', v); }),
					'DNS answer: ads never load and never use the tunnel. Needs DNS through the tunnel. Also in Global, not in Direct.'),
				pauseBox
			]),
			dim(section('Groups', [
				E('div', { 'class': 'tt-actions' }, [ button('Add group', 'add', function() { self.groupDialog(null); }) ]),
				groupBox,
				E('div', { 'class': 'tt-rdesc' }, 'Tunnel = the account on the Dashboard (or Balance). An account already connected there is shared, not connected twice.')
			], 'A rule can send sites to a group. Each group uses its own account. Accounts connect when a site needs them and disconnect after 5 minutes without use.')),
			dim(section('Rule list', [
				E('div', { 'class': 'tt-actions' }, [
					button('Add rule', 'add', function() { self.ruleDialog(-1, paint); }),
					button('Import Clash rules…', 'neutral', function() { self.importClashDialog(paint); }) ]),
				listBox
			], 'Checked from the top. The first match wins. Works in every mode. Rule-set entries come from their link or file: edit the list there, then press Update all.')),
			section('Rule-sets', [
				E('div', { 'class': 'tt-actions' }, [
					button('Add rule-set', 'add', function() { self.ruleSetDialog(null, paint); }),
					button('Update all', 'action', function(ev) { self.updateRuleSets(ev.currentTarget, paint); }) ]),
				setBox,
				row('Update every', select(g('ruleset_every', '24'), [ [ '24', '24 hours' ], [ '12', '12 hours' ], [ '72', '3 days' ], [ '168', '7 days' ], [ '0', 'Only when I press Update all' ] ], function(v) { self.set('ruleset_every', v); }),
					'Lists stay on the router, so rules keep working when a link is down.'),
				memNote
			], 'Lists from a link or file.'),
			E('div', { 'class': 'cbi-page-actions tt-pgact' }, [
				button('Save & Apply', 'apply', function(ev) { self.applySettings(ev.currentTarget); }), ' ',
				button('Reset', 'reset', function() { uci.unload(CONF); uci.load(CONF).then(function() { self.show('settings'); }); })
			])
		];
	},

	routing: function() {
		var r = this.get('routing', '');
		return /^(rule|global|direct)$/.test(r) ? r : (this.get('rules', '0') === '1' ? 'rule' : 'global');
	},

	autoRule: function() {
		if (!this.get('routing', '') && this.get('rules', '0') !== '1') this.set('routing', 'rule');
	},

	globalTargets: function() {
		var self = this;
		return [ [ '@tunnel', 'Tunnel (the Dashboard account)' ] ]
			.concat(this.groupNames().map(function(n) { return [ 'g:' + n, n + ' (group)' ]; }))
			.concat(this.profiles().map(function(p) { return [ p['.name'], p.name || p['.name'] ]; }))
			.concat([ [ '@direct', 'Direct (no tunnel)' ] ]);
	},

	groupSecs: function() { return uci.sections(CONF, 'group'); },

	groupNames: function() { return this.groupSecs().map(function(s) { return s.name || s['.name']; }); },

	groupMembers: function(s) { var v = s && s.member; return Array.isArray(v) ? v.slice() : (v ? [ v ] : []); },

	memberLabel: function(m) {
		if (m === '@tunnel') return 'Tunnel';
		if (m === '@direct') return 'Direct';
		if (m.indexOf('g:') === 0) return m.slice(2);
		var p = uci.get(CONF, m);
		return p ? (p.name || m) : m + ' (deleted)';
	},

	memberHint: function(m) {
		if (m === '@tunnel') {
			var cur = this.get('profile', ''), n = cur ? uci.get(CONF, cur, 'name') : '';
			return 'the Dashboard account' + (n ? ', now ' + n : '');
		}
		if (m === '@direct') return 'no tunnel';
		if (m.indexOf('g:') === 0) return 'group, uses what ' + m.slice(2) + ' uses';
		var p = uci.get(CONF, m) || {};
		if (p.type === 'xray') return 'Xray';
		if (p.type === 'zivpn') return 'ZiVPN · connects when used';
		if (p.mode === 'dns' || p.use_slowdns === '1') return 'SlowDNS · keeps sending DNS queries while connected';
		return 'SSH · connects when used, about 1–3 MB RAM';
	},

	paintGroups: function(box) {
		var self = this, gs = this.groupSecs(), st = this.rulesSt || {}, live = {}, saved = st.groups_now || {};
		(st.groups || []).forEach(function(x) { live[x.name] = x; });
		box.innerHTML = '';
		if (!gs.length) { box.appendChild(E('em', { 'class': 'tt-muted' }, 'No groups yet. Example: Bank on one account, Streaming on another.')); return; }
		var TYPE = { select: 'Select', fastest: 'Fastest', fallback: 'Fallback' };
		var t = table([ 'Name', 'Type', 'Accounts', 'Using now', 'Status', '' ], gs.map(function(s) {
			var id = s['.name'], name = s.name || id, type = s.type || 'select', mem = self.groupMembers(s), x = live[name], now, stat;
			if (type === 'select' && mem.length) {
				var cur = (x && x.now_key) || saved[name] || s.now || mem[0];
				now = select(cur, mem.map(function(m) { return [ m, self.memberLabel(m) ]; }), function(v) {
					uci.set(CONF, id, 'now', v);
					ctl([ 'group-set', name, v ]).then(function() { return self.loadRulesState(); }).then(function() { self.paintGroups(box); });
				});
				now.setAttribute('aria-label', name + ' uses');
			} else {
				now = x && x.now ? E('span', {}, [ x.now, x.ping_ms ? E('span', { 'class': 'tt-muted tt-mono' }, ' ' + x.ping_ms + ' ms') : '' ]) : E('span', { 'class': 'tt-muted' }, '—');
			}
			if (!x) stat = E('span', { 'class': 'tt-muted' }, st.at ? 'Save & Apply to use it' : '—');
			else if (x.state === 'in use') stat = E('span', {}, [ E('span', { 'class': 'tt-ok' }, '● in use'), E('span', { 'class': 'tt-muted' }, ' · ' + x.conns + (x.conns === 1 ? ' conn' : ' conns')) ]);
			else if (x.state === 'connecting') stat = E('span', { 'class': 'tt-busy' }, 'connecting…');
			else if (x.state === 'failed') stat = E('span', { 'class': 'tt-bad' }, 'could not connect');
			else stat = E('span', { 'class': 'tt-muted' }, x.used ? 'idle · used ' + self.ago(x.used) : 'idle');
			return [ E('strong', {}, name), TYPE[type] || type, E('span', { 'class': 'tt-muted' }, mem.map(function(m) { return self.memberLabel(m); }).join(' · ') || '—'), now, stat,
				E('span', { 'class': 'tt-rb' }, [ button('Edit', 'edit', function() { self.groupDialog(id); }), button('Delete', 'remove', function() { self.deleteGroup(id); }) ]) ];
		}));
		t.classList.add('tt-gt', 'tt-gtab');
		box.appendChild(t);
	},

	groupDialog: function(id) {
		var self = this, s = id ? (uci.get(CONF, id) || {}) : {}, oldName = s.name || '';
		var type = s.type || 'select', fail = s.fail || 'tunnel';
		var all = [ '@tunnel' ].concat(this.profiles().map(function(p) { return p['.name']; }),
			this.groupSecs().filter(function(x) { return x['.name'] !== id; }).map(function(x) { return 'g:' + (x.name || x['.name']); }), [ '@direct' ]);
		var chosen = id ? this.groupMembers(s).filter(function(m) { return all.indexOf(m) >= 0; }) : [ '@tunnel' ];
		var on = {};
		chosen.forEach(function(m) { on[m] = true; });
		var order = chosen.concat(all.filter(function(m) { return !on[m]; }));
		var nameIn = E('input', { 'class': 'cbi-input-text', 'type': 'text', 'value': oldName, 'maxlength': '40', 'placeholder': 'Bank' });
		var listBox = E('div'), nowBox = E('div'), nowWrap = E('div'), err = E('div', { 'class': 'tt-bad' }), nowSel = null;
		var ico = function(label, txt, dis, fn) { var b = button(txt, 'neutral', fn); b.classList.add('tt-ric'); b.setAttribute('aria-label', label); b.title = label; if (dis) b.disabled = true; return b; };
		var paintNow = function() {
			nowBox.innerHTML = '';
			nowWrap.style.display = type === 'select' ? '' : 'none';
			var mem = order.filter(function(m) { return on[m]; });
			var cur = mem.indexOf(nowSel ? nowSel.value : s.now) >= 0 ? (nowSel ? nowSel.value : s.now) : mem[0];
			nowSel = select(cur || '', mem.length ? mem.map(function(m) { return [ m, self.memberLabel(m) ]; }) : [ [ '', '— tick an account —' ] ], function() {});
			nowBox.appendChild(nowSel);
		};
		var paintList = function() {
			listBox.innerHTML = '';
			listBox.appendChild(E('table', { 'class': 'table tt-table tt-gm' }, order.map(function(m, i) {
				var cb = E('input', { 'type': 'checkbox', 'checked': on[m] ? '' : null, 'aria-label': self.memberLabel(m), 'change': function(ev) { if (ev.target.checked) on[m] = true; else delete on[m]; paintNow(); } });
				return E('tr', { 'class': 'tr' }, [
					E('td', { 'class': 'td', 'style': 'width:2em' }, cb),
					E('td', { 'class': 'td left' }, [ E('strong', {}, self.memberLabel(m)), E('span', { 'class': 'tt-muted' }, ' · ' + self.memberHint(m)) ]),
					E('td', { 'class': 'td right' }, E('span', { 'class': 'tt-rb' }, [
						ico('Move up', '↑', i === 0, function() { order.splice(i - 1, 0, order.splice(i, 1)[0]); paintList(); paintNow(); }),
						ico('Move down', '↓', i === order.length - 1, function() { order.splice(i + 1, 0, order.splice(i, 1)[0]); paintList(); paintNow(); }) ]))
				]);
			})));
		};
		var typeSel = select(type, [ [ 'select', 'Select: you pick the account' ], [ 'fastest', 'Fastest: lowest ping, checked every 5 minutes while in use' ], [ 'fallback', 'Fallback: the first one that works, top to bottom' ] ],
			function(v) { type = v; paintNow(); });
		var failSel = select(fail, [ [ 'tunnel', 'Use Tunnel' ], [ 'block', 'Block' ] ], function(v) { fail = v; });
		var save = button('Save', 'positive', function() {
			var n = nameIn.value.trim(), mem = order.filter(function(m) { return on[m]; });
			var taken = self.groupNames().filter(function(x) { return x !== oldName; });
			var e = '';
			if (!n) e = 'Give the group a name.';
			else if (/[,"\\]/.test(n) || n.length > 40) e = 'No commas or quotes, at most 40 characters.';
			else if (/^(tunnel|proxy|direct|block|reject|reject-drop|match|global|tomato|mode)$/i.test(n)) e = 'That name is a built-in action. Pick another one.';
			else if (taken.indexOf(n) >= 0) e = 'There is already a group called ' + n + '.';
			else if (!mem.length) e = 'Tick at least one account.';
			else if (!id && self.groupSecs().length >= 8) e = 'At most 8 groups.';
			if (e) { err.textContent = e; return; }
			var sid = id || uci.add(CONF, 'group');
			uci.set(CONF, sid, 'name', n);
			uci.set(CONF, sid, 'type', type);
			uci.set(CONF, sid, 'member', mem);
			uci.set(CONF, sid, 'fail', fail);
			if (type === 'select' && nowSel && nowSel.value) uci.set(CONF, sid, 'now', nowSel.value);
			else uci.unset(CONF, sid, 'now');
			if (oldName && oldName !== n) self.renameGroup(oldName, n);
			ui.hideModal();
			self.show('settings');
		});
		paintList();
		paintNow();
		nowWrap.appendChild(mfield('Use now', nowBox, 'Select only. Also changeable in the table and in Zashboard › Proxies.'));
		ui.showModal(id ? 'Edit group: ' + oldName : 'Add group', [
			mfield('Name', nameIn, 'Used in rules. Renaming updates the rules for you.'),
			mfield('Type', typeSel),
			mfield('Accounts', listBox, 'Order matters for Fallback. Accounts connect when a site needs them and disconnect after 5 minutes without use. At most 3 SSH / ZiVPN accounts stay connected for groups at a time. Xray accounts do not count.'),
			nowWrap,
			mfield('When none works', failSel),
			err,
			mfoot([ E('button', { 'class': 'btn cbi-button', 'click': ui.hideModal }, 'Cancel'), save ])
		]);
	},

	renameGroup: function(from, to) {
		var self = this;
		this.setRules(this.rulesList().map(function(l) {
			var f = l.split(',');
			if (f.length >= 3 && f[2].trim() === from) { f[2] = to; return f.join(','); }
			return l;
		}));
		if (this.get('rules_default', 'tunnel') === from) this.set('rules_default', to);
		if (this.get('global_use', '') === 'g:' + from) this.set('global_use', to === 'Tunnel' ? '@tunnel' : 'g:' + to);
		this.groupSecs().forEach(function(x) {
			var m = self.groupMembers(x), i = m.indexOf('g:' + from);
			if (i >= 0) { m[i] = 'g:' + to; uci.set(CONF, x['.name'], 'member', m); }
		});
	},

	deleteGroup: function(id) {
		var self = this, name = uci.get(CONF, id, 'name') || id;
		var used = this.rulesList().filter(function(l) { var f = l.split(','); return f.length >= 3 && f[2].trim() === name; }).length;
		if (!confirm('Delete group "' + name + '"?' + (used ? ' ' + used + (used === 1 ? ' rule uses' : ' rules use') + ' it; they will go through Tunnel.' : ''))) return;
		this.renameGroup(name, 'Tunnel');
		if (this.get('rules_default', 'tunnel') === 'Tunnel') this.set('rules_default', 'tunnel');
		this.groupSecs().forEach(function(x) {
			var m = self.groupMembers(x).filter(function(v) { return v !== 'g:Tunnel'; });
			uci.set(CONF, x['.name'], 'member', m.length ? m : [ '@tunnel' ]);
		});
		uci.remove(CONF, id);
		this.show('settings');
	},

	loadRulesState: function() {
		var self = this;
		return ctlJSON([ 'rules-state' ]).then(function(s) { self.rulesSt = s || {}; return self.rulesSt; });
	},

	ruleBadge: function(a) {
		a = String(a || 'Tunnel');
		if (/^dir/i.test(a)) return E('span', { 'class': 'tt-rk tt-rk-d' }, 'Direct');
		if (/^(blo|rej)/i.test(a)) return E('span', { 'class': 'tt-rk tt-rk-b' }, 'Block');
		if (/^(tunnel|proxy)$/i.test(a)) return E('span', { 'class': 'tt-rk tt-rk-t' }, 'Tunnel');
		var ok = this.groupNames().indexOf(a) >= 0;
		return E('span', { 'class': 'tt-rk tt-rk-g' + (ok ? '' : ' tt-rk-x'), 'title': ok ? 'Group' : 'This group does not exist, so the rule is skipped' }, a);
	},

	ruleParts: function(line) {
		var f = String(line || '').split(',');
		var t = (f[0] || '').trim().toUpperCase(), v = (f[1] || '').trim(), a = (f[2] || '').trim();
		a = /^dir/i.test(a) ? 'Direct' : (/^(blo|rej)/i.test(a) ? 'Block' : (!a || /^(tunnel|proxy)$/i.test(a) ? 'Tunnel' : a));
		return { t: t, v: v, a: a };
	},

	ruleKey: function(p) {
		var v = p.v;
		if (/^DOMAIN/.test(p.t)) v = v.toLowerCase().replace(/^\*?\./, '').replace(/\.$/, '');
		if (p.t === 'GEOIP') v = v.toUpperCase();
		if (/^IP-CIDR/.test(p.t) && v.indexOf('/') < 0) v += (v.indexOf(':') >= 0 ? '/128' : '/32');
		return p.t + ',' + v + ',' + p.a;
	},

	ruleText: function(p) {
		if (p.t === 'RULE-SET') return E('span', {}, [ this.ruleSetName(p.v), ' ', E('span', { 'class': 'tt-muted' }, this.ruleSetCount(p.v)) ]);
		if (p.t === 'GEOIP' && p.v.toUpperCase() === 'ID') return E('span', { 'class': 'tt-mono' }, [ 'ID ', E('span', { 'class': 'tt-muted' }, '(Indonesian IPs)') ]);
		return E('span', { 'class': 'tt-mono' }, p.v);
	},

	ruleSetCount: function(id) {
		if (id === 'builtin_ads') return '(35 sites)';
		var m = ((this.rulesSt || {}).sets || {})[id];
		return m && m.total ? '(' + m.total.toLocaleString() + ')' : '(not downloaded yet)';
	},

	paintRuleList: function(box) {
		var self = this, rs = this.rulesList(), st = this.rulesSt || {}, hits = st.hits || [], keys = (st.rules || []);
		box.innerHTML = '';
		var hitOf = function(p) { var i = keys.indexOf(self.ruleKey(p)); return i >= 0 && hits[i] != null ? hits[i].toLocaleString() : '—'; };
		var ico = function(label, txt, dis, fn) { var b = button(txt, 'neutral', fn); b.classList.add('tt-ric'); b.setAttribute('aria-label', label); b.title = label; if (dis) b.disabled = true; return b; };
		if (!rs.length) box.appendChild(E('em', { 'class': 'tt-muted' }, 'No rules yet. Press Add rule or Import Clash rules.'));
		var rows = rs.map(function(line, i) {
			var p = self.ruleParts(line);
			return [ E('span', { 'class': 'tt-mono' }, String(i + 1)), E('span', { 'class': 'tt-rt' }, p.t), self.ruleText(p), self.ruleBadge(p.a), E('span', { 'class': 'tt-mono' }, hitOf(p)),
				E('span', { 'class': 'tt-rb' }, [
					ico('Move up', '↑', i === 0, function() { var a = self.rulesList(); var x = a.splice(i, 1)[0]; a.splice(i - 1, 0, x); self.setRules(a); self.paintRuleList(box); }),
					ico('Move down', '↓', i === rs.length - 1, function() { var a = self.rulesList(); var x = a.splice(i, 1)[0]; a.splice(i + 1, 0, x); self.setRules(a); self.paintRuleList(box); }),
					button('Edit', 'edit', function() { self.ruleDialog(i, function() { self.paintRuleList(box); }); }),
					button('Delete', 'remove', function() { var a = self.rulesList(); a.splice(i, 1); self.setRules(a); self.paintRuleList(box); })
				]) ];
		});
		rows.push([ E('span', { 'class': 'tt-muted' }, '—'), E('span', { 'class': 'tt-rt' }, 'MATCH'), E('span', { 'class': 'tt-muted' }, 'everything else'),
			this.ruleBadge(this.get('rules_default', 'tunnel')), E('span', { 'class': 'tt-mono' }, hits.length && keys.length === hits.length - 1 ? hits[hits.length - 1].toLocaleString() : '—'),
			E('span', { 'class': 'tt-muted' }, 'set above') ]);
		var t = table([ '#', 'Type', 'Match', 'Action', 'Hits', '' ], rows);
		t.classList.add('tt-gt');
		box.appendChild(t);
		if (st.skipped && st.skipped.length) box.appendChild(E('div', { 'class': 'tt-note tt-bad' }, 'Skipped: ' + st.skipped.join(' · ')));
	},

	paintRuleSets: function(box) {
		var self = this, metas = (this.rulesSt || {}).sets || {};
		box.innerHTML = '';
		var sets = uci.sections(CONF, 'ruleset');
		if (!sets.length) { box.appendChild(E('em', { 'class': 'tt-muted' }, 'No rule-sets. Add a link to an ad list or a Clash rule-provider file.')); return; }
		var used = {};
		this.rulesList().forEach(function(l) { var p = self.ruleParts(l); if (p.t === 'RULE-SET') used[p.v] = true; });
		var t = table([ 'Name', 'Source', 'Entries', 'Updated', '' ], sets.map(function(s) {
			var id = s['.name'], m = metas[id] || {};
			var upd = m.updated ? self.ago(m.updated) : 'never';
			var state = m.error ? E('span', {}, [ E('span', { 'class': 'tt-bad' }, '✗ '), m.error, m.updated ? ' · using the copy from ' + upd : '' ])
				: (m.updated ? E('span', {}, [ E('span', { 'class': 'tt-ok' }, '✓ '), upd ]) : E('span', { 'class': 'tt-muted' }, 'not downloaded yet'));
			return [
				E('span', {}, [ E('strong', {}, s.name || id), used[id] ? '' : E('div', { 'class': 'tt-muted tt-ss' }, 'not used by any rule') ]),
				E('span', { 'class': 'tt-mono tt-su', 'title': s.url || '' }, (s.url || '').replace(/^(https?|file):\/\//, '')),
				E('span', { 'class': 'tt-mono' }, m.total ? m.total.toLocaleString() : '—'),
				state,
				E('span', { 'class': 'tt-rb' }, [
					button('Edit', 'edit', function() { self.ruleSetDialog(id, self.refs.rulesPaint); }),
					button('Delete', 'remove', function() {
						var a = self.rulesList().filter(function(l) { var p = self.ruleParts(l); return !(p.t === 'RULE-SET' && p.v === id); });
						self.setRules(a);
						uci.remove(CONF, id);
						self.refs.rulesPaint();
					})
				])
			];
		}));
		t.classList.add('tt-gt');
		box.appendChild(t);
	},

	ruleMB: function(n) {
		var mb = n * 24 / 1048576;
		return (mb < 1 ? '<1' : (mb < 10 ? mb.toFixed(1) : Math.round(mb))) + ' MB';
	},

	paintRuleMem: function(el) {
		var st = this.rulesSt || {}, n = st.entries || 0;
		el.textContent = n ? 'In memory: ' + n.toLocaleString() + ' entries · about ' + this.ruleMB(n) + ' RAM.' : '';
	},

	ago: function(ts) {
		var s = Math.max(0, Date.now() / 1000 - ts);
		if (s < 90) return 'just now';
		if (s < 5400) return Math.round(s / 60) + ' min ago';
		if (s < 129600) return Math.round(s / 3600) + ' h ago';
		return Math.round(s / 86400) + ' days ago';
	},

	updateRuleSets: function(btn, paint) {
		var self = this;
		var was = JSON.parse(this.snap || '{}'), now = uci.get(CONF, 'main') || {};
		if (this.setsKey() !== this.snapSets || JSON.stringify(was.rule || null) !== JSON.stringify(now.rule || null) || was.rules !== now.rules) {
			ui.addNotification(null, E('p', 'Saving first, then the rule-sets download.'), 'info');
			return this.applySettings(btn);
		}
		if (btn) btn.disabled = true;
		var before = JSON.stringify((this.rulesSt || {}).sets || {});
		ctl([ 'ruleset-update' ]).then(function() {
			ui.addNotification(null, E('p', 'Downloading rule-sets…'), 'info');
			var n = 0;
			var tick = function() {
				self.loadRulesState().then(function(s) {
					paint();
					n++;
					if (JSON.stringify(s.sets || {}) === before && n < 30) setTimeout(tick, 3000);
					else if (btn) btn.disabled = false;
				});
			};
			setTimeout(tick, 3000);
		});
	},

	ruleDialog: function(idx, done) {
		var self = this, rs = this.rulesList(), cur = idx >= 0 ? this.ruleParts(rs[idx]) : { t: 'DOMAIN-SUFFIX', v: '', a: 'Direct' };
		var TYPES = [ [ 'DOMAIN-SUFFIX', 'Site ends with (DOMAIN-SUFFIX)' ], [ 'DOMAIN', 'Exact site (DOMAIN)' ], [ 'DOMAIN-KEYWORD', 'Site contains (DOMAIN-KEYWORD)' ],
			[ 'IP-CIDR', 'IP / CIDR (IP-CIDR)' ], [ 'GEOIP', 'Indonesian IPs (GEOIP,ID)' ], [ 'DST-PORT', 'Port (DST-PORT)' ], [ 'RULE-SET', 'Rule-set (RULE-SET)' ] ];
		var HINT = { 'DOMAIN-SUFFIX': 'Subdomains count: shopee.co.id also catches api.shopee.co.id.', 'DOMAIN': 'Only this exact name.', 'DOMAIN-KEYWORD': 'Any site with this word in its name.',
			'IP-CIDR': 'One IP or CIDR, e.g. 1.2.3.4 or 10.0.0.0/8.', 'GEOIP': 'All Indonesian IP ranges.', 'DST-PORT': 'One port or a range, e.g. 5000-5100.', 'RULE-SET': 'A list from Rule-sets below.' };
		var type = cur.t, act = cur.a;
		var multi = idx < 0;
		var valWrap = E('div'), hint = E('div', { 'class': 'tt-mfh' }), preview = E('div', { 'class': 'tt-note' }), err = E('div', { 'class': 'tt-bad' });
		var val = null;
		var setOpts = function() { return [ [ 'builtin_ads', 'Built-in ads (35 sites)' ] ].concat(uci.sections(CONF, 'ruleset').map(function(s) { return [ s['.name'], s.name || s['.name'] ]; })); };
		var paintHint = function() {
			hint.innerHTML = '';
			if (type !== 'RULE-SET') { hint.textContent = HINT[type] + (multi && type !== 'GEOIP' ? ' One per line.' : ''); return; }
			var id = val.value;
			if (id === 'builtin_ads') { hint.textContent = 'Built into Tomato Tunnel, so it cannot be edited. To let a site through, add a Direct or Tunnel rule above this one.'; return; }
			var src = uci.get(CONF, id, 'url') || '';
			if (isLocalLink(src)) hint.appendChild(E('span', {}, [ 'Entries come from the file ', E('code', {}, src.replace(/^file:\/\//, '')), ' on the router. Edit that file, then press Update all under Rule-sets.' ]));
			else hint.appendChild(E('span', {}, [ 'Entries come from ', E('code', {}, src || '—'), '. To change them, edit the list at that link, then press Update all under Rule-sets. Copy on the router: ',
				E('code', {}, '/etc/tomato-tunnel/rulesets/' + id + '.list'), ' (replaced on every update).' ]));
		};
		var paintVal = function() {
			valWrap.innerHTML = '';
			if (type === 'RULE-SET') val = select(cur.t === 'RULE-SET' ? cur.v : 'builtin_ads', setOpts(), function() { paintHint(); upd(); });
			else if (type === 'GEOIP') val = E('input', { 'class': 'cbi-input-text', 'type': 'text', 'value': 'ID', 'readonly': '' });
			else if (multi) val = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'rows': '4', 'spellcheck': 'false', 'style': 'min-height:6em', 'placeholder': type === 'IP-CIDR' ? '10.0.0.0/8' : (type === 'DST-PORT' ? '5000-5100' : 'shopee.co.id\ntokopedia.com'), 'input': function() { upd(); } }, cur.t === type ? cur.v : '');
			else val = E('input', { 'class': 'cbi-input-text tt-mono', 'type': 'text', 'value': cur.t === type ? cur.v : '', 'spellcheck': 'false', 'input': function() { upd(); } });
			valWrap.appendChild(val);
			paintHint();
			upd();
		};
		var values = function() {
			if (type === 'GEOIP') return [ 'ID' ];
			if (type === 'RULE-SET') return [ val.value ];
			return String(val.value || '').split('\n').map(function(x) { return x.split('#')[0].trim().replace(/^https?:\/\//, '').replace(/\/.*$/, ''); }).filter(function(x) { return x; });
		};
		var bad = function(v) {
			if (/^DOMAIN/.test(type)) return !/^[*.+]*[a-z0-9_-]+([.][a-z0-9_-]+)*$/i.test(v) || (type !== 'DOMAIN-KEYWORD' && v.replace(/^[*.+]+/, '').indexOf('.') < 0);
			if (type === 'IP-CIDR') return !/^[0-9a-f:.]+(\/\d{1,3})?$/i.test(v);
			if (type === 'DST-PORT') { var m = /^(\d+)(-(\d+))?$/.exec(v); return !m || +m[1] < 1 || +m[1] > 65535 || (m[3] && (+m[3] < +m[1] || +m[3] > 65535)); }
			return false;
		};
		var lines = function() {
			return values().map(function(v) {
				var t = type;
				if (t === 'IP-CIDR' && v.indexOf(':') >= 0) t = 'IP-CIDR6';
				if (/^DOMAIN/.test(t)) v = v.toLowerCase().replace(/^[*.+]+/, '');
				return t + ',' + v + ',' + act;
			});
		};
		var addBtn = button(multi ? 'Add' : 'Save', 'positive', function() {
			var vs = values(), wrong = vs.filter(bad);
			if (!vs.length) { err.textContent = 'Fill in at least one value.'; return; }
			if (wrong.length) { err.textContent = 'Not valid: ' + wrong.join(', '); return; }
			var a = self.rulesList(), ls = lines();
			if (idx >= 0) a.splice(idx, 1, ls[0]);
			else if (pos.value === 'top') a = ls.concat(a);
			else a = a.concat(ls);
			self.setRules(a);
			self.autoRule();
			ui.hideModal();
			done();
			self.show('settings');
		});
		var upd = function() {
			err.textContent = '';
			var n = values().length;
			if (multi) addBtn.textContent = n > 1 ? 'Add ' + n + ' rules' : 'Add rule';
			var ls = n ? lines() : [];
			preview.textContent = ls.length ? (ls.length > 1 ? 'Adds ' + ls[0] + ' and ' + (ls.length - 1) + ' more.' : ls[0]) : '';
		};
		var actOpts = [ [ 'Tunnel', 'Tunnel: through the VPN account' ], [ 'Direct', 'Direct: skip the tunnel' ], [ 'Block', 'Block: not allowed to load' ] ]
			.concat(this.groupNames().map(function(n) { return [ n, n + ': group, uses its account' ]; }));
		if (!actOpts.some(function(o) { return o[0] === act; })) actOpts.push([ act, act + ' (missing group)' ]);
		var actSel = select(act, actOpts, function(v) { act = v; upd(); });
		var pos = select('bottom', [ [ 'bottom', 'Bottom of the list' ], [ 'top', 'Top of the list (checked first)' ] ], function() {});
		var typeSel = select(type, TYPES, function(v) { type = v; paintVal(); });
		ui.showModal(idx >= 0 ? 'Edit rule' : 'Add rule', [
			mfield('Type', typeSel),
			mfield(multi ? 'Values' : 'Value', valWrap, hint),
			mfield('Action', actSel),
			multi ? mfield('Position', pos) : '',
			preview, err,
			mfoot([ E('button', { 'class': 'btn cbi-button', 'click': ui.hideModal }, 'Cancel'), addBtn ])
		]);
		paintVal();
	},

	ruleSetDialog: function(id, done) {
		var self = this, s = id ? (uci.get(CONF, id) || {}) : {};
		var name = E('input', { 'class': 'cbi-input-text', 'type': 'text', 'value': s.name || '', 'placeholder': 'Ads' });
		var url = E('input', { 'class': 'cbi-input-text tt-mono', 'type': 'text', 'value': s.url || '', 'spellcheck': 'false', 'placeholder': 'https://…/list.txt' });
		var use = select('Block', [ [ 'Block', 'New rule: Block' ], [ 'Direct', 'New rule: Direct' ], [ 'Tunnel', 'New rule: Tunnel' ], [ '', 'Only save the list' ] ], function() {});
		var out = E('div'), err = E('div', { 'class': 'tt-bad' });
		var test = button('Test link', 'action', function(ev) {
			var b = ev.currentTarget, u = url.value.trim();
			if (!LINK_RE.test(u)) { err.textContent = LINK_ERR; return; }
			err.textContent = ''; b.disabled = true;
			out.innerHTML = ''; out.appendChild(E('em', { 'class': 'tt-muted' }, isLocalLink(u) ? 'Reading…' : 'Downloading…'));
			ctlJSON([ 'ruleset-test', u ]).then(function(r) {
				b.disabled = false; out.innerHTML = '';
				if (!r || r.error) { out.appendChild(E('div', { 'class': 'tt-bad' }, '✗ ' + ((r && r.error) || 'no answer'))); return; }
				var t = r.stats || {};
				out.appendChild(E('div', { 'class': 'tt-box tt-rchk' }, [
					E('div', { 'class': 'tt-drow' }, [ E('span', {}, [ E('span', { 'class': 'tt-ok' }, '✓ '), isLocalLink(u) ? 'Read' : 'Downloaded' ]), E('span', { 'class': 'tt-mono' }, fmtBytes(t.bytes)) ]),
					E('div', { 'class': 'tt-drow' }, [ E('span', { 'class': 'tt-muted' }, 'Format found'), E('span', {}, t.format || '?') ]),
					E('div', { 'class': 'tt-drow' }, [ E('span', { 'class': 'tt-muted' }, 'Entries'), E('span', { 'class': 'tt-mono' }, (t.total || 0).toLocaleString()) ]),
					E('div', { 'class': 'tt-drow' }, [ E('span', { 'class': 'tt-muted' }, 'Skipped lines'), E('span', { 'class': 'tt-mono' }, String(t.skipped || 0)) ]),
					E('div', { 'class': 'tt-drow' }, [ E('span', { 'class': 'tt-muted' }, 'Extra RAM'), E('span', { 'class': 'tt-mono' }, '≈ ' + Math.max(1, Math.round((t.memory_kb || 0) / 1024)) + ' MB') ])
				]));
			});
		});
		var label = function() { test.textContent = isLocalLink(url.value.trim()) ? 'Check file' : 'Test link'; };
		url.addEventListener('input', label);
		label();
		var up = button('Upload file…', 'neutral', function(ev) {
			var b = ev.currentTarget;
			pickFile('.txt,.list,.yaml,.yml,.conf,.hosts,text/plain', function(file) {
				if (file.size > 32 * 1048576) { err.textContent = 'The file is larger than 32 MB.'; return; }
				var base = file.name.replace(/\.[^.]*$/, '');
				if (!name.value.trim()) name.value = base.slice(0, 40);
				err.textContent = ''; b.disabled = true;
				out.innerHTML = ''; out.appendChild(E('em', { 'class': 'tt-muted' }, 'Uploading ' + file.name + '…'));
				uploadTo(file, '/tmp/tt-list.upload').then(function() {
					return ctl([ 'list-save', file.name ]);
				}).then(function(res) {
					b.disabled = false;
					res = (res || '').trim();
					if (res.charAt(0) !== '/') throw new Error(res || 'could not save the file');
					url.value = res;
					label();
					test.click();
				}).catch(function(e) {
					b.disabled = false; out.innerHTML = '';
					err.textContent = 'Upload: ' + ((e && e.message) || e);
				});
			});
		});
		ui.showModal(id ? 'Edit rule-set' : 'Add rule-set', [
			mfield('Name', name),
			mfield('Link or file', E('div', { 'class': 'tt-inline' }, [ url, up ]), 'A link, or a file on the router such as /etc/tomato-tunnel/lists/ads.txt. Upload file… copies a file from this device to /etc/tomato-tunnel/lists/. Domain list, hosts file, adblock ||site^, Clash YAML or Clash list. Max 500,000 entries.'),
			id ? E('div', { 'class': 'tt-mfh tt-mpath' }, [ 'Downloaded copy on the router: ', E('code', {}, '/etc/tomato-tunnel/rulesets/' + id + '.list'), isLocalLink(s.url) ? '. To change the entries, edit the file above on the router, then press Update all.' : '. It is replaced on every update, so change the list at the link above, then press Update all.' ]) : '',
			id ? '' : mfield('Use it as', use),
			out, err,
			mfoot([ E('button', { 'class': 'btn cbi-button', 'click': ui.hideModal }, 'Cancel'), test,
				button('Save', 'positive', function() {
					var n = name.value.trim(), u = url.value.trim();
					if (!n) { err.textContent = 'Give it a name.'; return; }
					if (!LINK_RE.test(u)) { err.textContent = LINK_ERR; return; }
					var sid = id;
					if (!sid) {
						var base = 'rs_' + (n.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 30) || 'list'), k = base, i = 2;
						while (uci.get(CONF, k)) k = base + '_' + (i++);
						sid = uci.add(CONF, 'ruleset', k);
						if (use.value) {
							var a = self.rulesList();
							a.push('RULE-SET,' + sid + ',' + use.value);
							self.setRules(a);
							self.autoRule();
						}
					}
					uci.set(CONF, sid, 'name', n);
					uci.set(CONF, sid, 'url', u);
					ui.hideModal();
					ui.addNotification(null, E('p', 'Press Save & Apply. The list is downloaded right after.'), 'info');
					done();
				}) ])
		]);
	},

	importClashDialog: function(done) {
		var self = this;
		var SUP = { 'DOMAIN': 1, 'DOMAIN-SUFFIX': 1, 'DOMAIN-KEYWORD': 1, 'IP-CIDR': 1, 'IP-CIDR6': 1, 'GEOIP': 1, 'DST-PORT': 1, 'RULE-SET': 1 };
		var ta = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'rows': '8', 'spellcheck': 'false', 'style': 'min-height:10em', 'aria-label': 'Clash rules',
			'placeholder': 'rules:\n  - DOMAIN-SUFFIX,klikbca.com,DIRECT\n  - DOMAIN-KEYWORD,ads,REJECT\n  - MATCH,Proxy', 'input': function() { parse(); } });
		var groupsBox = E('div'), sumBox = E('div'), map = {}, parsed = null;
		var clean = function(gname) { return gname.replace(/[^\p{L}\p{N} ._&()+\/-]/gu, '').replace(/\s+/g, ' ').trim().slice(0, 40); };
		var keepable = function(gname) { var n = clean(gname); return !!n && !/^(tunnel|proxy|direct|block|reject|reject-drop|match|global|tomato|mode)$/i.test(n); };
		var guess = function(gname) {
			if (/direct|lokal|local|bypass|langsung/i.test(gname)) return 'Direct';
			if (/reject|block|ads|iklan|adblock|blok/i.test(gname)) return 'Block';
			if (!keepable(gname) || /global|proxy|select|auto|final|match|lainnya|other/i.test(gname)) return 'Tunnel';
			return 'group';
		};
		var findSet = function(v) {
			var lv = v.toLowerCase(), hit = null;
			uci.sections(CONF, 'ruleset').forEach(function(s) { if (s['.name'].toLowerCase() === lv || (s.name || '').toLowerCase() === lv) hit = s['.name']; });
			return hit;
		};
		var parse = function() {
			var out = { rules: [], match: null, skipped: [], sets: [] }, groups = {};
			ta.value.split('\n').forEach(function(l) {
				l = l.trim().replace(/^-\s*/, '').replace(/^['"]|['"]$/g, '').trim();
				if (!l || l[0] === '#' || /^[a-z-]+:\s*$/i.test(l)) return;
				var f = l.split(',').map(function(x) { return x.trim(); }), t = (f[0] || '').toUpperCase();
				if (t === 'MATCH' || t === 'FINAL') { if (f[1]) { out.match = f[1]; groups[f[1]] = 1; } return; }
				if (!SUP[t] || f.length < 3) { out.skipped.push(l); return; }
				if (t === 'GEOIP' && f[1].toUpperCase() !== 'ID') { out.skipped.push(l); return; }
				if (t === 'RULE-SET') { var sid = findSet(f[1]); if (!sid) { out.sets.push(f[1]); return; } f[1] = sid; }
				groups[f[2]] = 1;
				out.rules.push({ t: t, v: f[1], g: f[2] });
			});
			parsed = out;
			groupsBox.innerHTML = '';
			Object.keys(groups).forEach(function(gname) {
				if (!map[gname]) map[gname] = guess(gname);
				var gopts = [ [ 'Tunnel', 'Tunnel' ], [ 'Direct', 'Direct' ], [ 'Block', 'Block' ] ];
				if (keepable(gname)) gopts.unshift([ 'group', 'Keep as group "' + clean(gname) + '"' ]);
				groupsBox.appendChild(E('div', { 'class': 'tt-drow' }, [ E('span', { 'class': 'tt-mono' }, gname),
					E('span', {}, select(map[gname], gopts, function(v) { map[gname] = v; summary(); })) ]));
			});
			if (Object.keys(groups).length) groupsBox.insertBefore(E('div', { 'class': 'tt-mfl' }, 'Groups found'), groupsBox.firstChild);
			summary();
		};
		var summary = function() {
			sumBox.innerHTML = '';
			if (!parsed || (!parsed.rules.length && !parsed.match && !parsed.skipped.length)) return;
			var nm = function(g) { return map[g] === 'group' ? clean(g) : map[g]; };
			var have = self.groupNames(), fresh = {};
			Object.keys(map).forEach(function(g) { if (map[g] === 'group' && have.indexOf(clean(g)) < 0) fresh[clean(g)] = 1; });
			var nf = Object.keys(fresh).length;
			var kids = [ E('div', {}, [ E('span', { 'class': 'tt-ok' }, '✓ '), parsed.rules.length + ' rules ready' + (parsed.match ? ' · MATCH sets “When nothing matches” to ' + nm(parsed.match) : '') ]) ];
			if (nf) kids.push(E('div', {}, [ E('span', { 'class': have.length + nf > 8 ? 'tt-bad' : 'tt-busy' }, have.length + nf > 8 ? '✗ ' : '! '),
				have.length + nf > 8 ? 'Too many groups: at most 8. Set some to Tunnel.' : nf + (nf === 1 ? ' new group' : ' new groups') + ', starting with Tunnel only: tick your accounts in Groups.' ]));
			if (parsed.sets.length) kids.push(E('div', {}, [ E('span', { 'class': 'tt-busy' }, '! '), 'RULE-SET ' + parsed.sets.join(', ') + ': add it under Rule-sets first, skipped for now' ]));
			if (parsed.skipped.length) kids.push(E('div', {}, [ E('span', { 'class': 'tt-bad' }, '✗ '), parsed.skipped.length + ' skipped (not usable on a router): ' + parsed.skipped.slice(0, 3).join(' · ') + (parsed.skipped.length > 3 ? ' …' : '') ]));
			sumBox.appendChild(E('div', { 'class': 'tt-box tt-rchk' }, kids));
			impBtn.textContent = 'Import ' + parsed.rules.length + ' rules';
		};
		var place = select('after', [ [ 'after', 'After my rules' ], [ 'before', 'Before my rules' ], [ 'replace', 'Replace all my rules' ] ], function() {});
		var impBtn = button('Import', 'positive', function() {
			if (!parsed || (!parsed.rules.length && !parsed.match)) return;
			var have = self.groupNames(), need = {};
			Object.keys(map).forEach(function(g) { if (map[g] === 'group' && have.indexOf(clean(g)) < 0) need[clean(g)] = 1; });
			if (have.length + Object.keys(need).length > 8) return;
			Object.keys(need).forEach(function(n) {
				var sid = uci.add(CONF, 'group');
				uci.set(CONF, sid, 'name', n);
				uci.set(CONF, sid, 'type', 'select');
				uci.set(CONF, sid, 'member', [ '@tunnel' ]);
				uci.set(CONF, sid, 'fail', 'tunnel');
			});
			var act = function(g) { return map[g] === 'group' ? clean(g) : map[g]; };
			var ls = parsed.rules.map(function(r) { return r.t + ',' + r.v + ',' + act(r.g); });
			var a = self.rulesList();
			a = place.value === 'replace' ? ls : (place.value === 'before' ? ls.concat(a) : a.concat(ls));
			self.setRules(a);
			if (parsed.match) self.set('rules_default', map[parsed.match] === 'group' ? clean(parsed.match) : map[parsed.match].toLowerCase());
			self.autoRule();
			ui.hideModal();
			done();
			self.show('settings');
		});
		var ferr = E('div', { 'class': 'tt-bad' });
		var choose = button('Choose file…', 'neutral', function() {
			pickFile('.yaml,.yml,.txt,.conf,.list,text/plain', function(file) {
				ferr.textContent = '';
				if (file.size > 5 * 1048576) { ferr.textContent = 'The file is larger than 5 MB. Put big lists in a rule-set instead.'; return; }
				var rd = new FileReader();
				rd.onload = function() {
					var txt = String(rd.result || ''), m = txt.match(/^rules:[ \t]*\r?\n([\s\S]*?)(?=^[A-Za-z][\w-]*:|(?![\s\S]))/m);
					ta.value = m ? 'rules:\n' + m[1].replace(/\s+$/, '') + '\n' : txt;
					parse();
				};
				rd.onerror = function() { ferr.textContent = 'Could not read ' + file.name + '.'; };
				rd.readAsText(file);
			});
		});
		ui.showModal('Import Clash rules', [
			E('div', { 'class': 'tt-mfh tt-mintro' }, 'Paste the rules: part of an OpenClash / Clash config, or choose the config file. Each proxy group can stay a group, or become Tunnel, Direct or Block.'),
			ta, E('div', { 'class': 'tt-inline', 'style': 'margin:.4em 0' }, [ choose ]), ferr, groupsBox, sumBox,
			mfield('Put them', place),
			mfoot([ E('button', { 'class': 'btn cbi-button', 'click': ui.hideModal }, 'Cancel'), impBtn ])
		]);
	},

	renderSchedule: function() {
		var self = this, box = E('div', { 'class': 'tt-sched' });
		var DAYS = [ [ 'daily', 'Every day' ], [ 'weekdays', 'Mon–Fri' ], [ 'weekend', 'Sat–Sun' ], [ 'mon', 'Mon' ], [ 'tue', 'Tue' ], [ 'wed', 'Wed' ], [ 'thu', 'Thu' ], [ 'fri', 'Fri' ], [ 'sat', 'Sat' ], [ 'sun', 'Sun' ] ];
		var MODES = [ [ 'manual', 'Manual' ], [ 'fallback', 'Fallback' ], [ 'auto', 'Auto' ], [ 'balance', 'Balance' ] ];
		var ROUTES = [ [ 'rule', 'Rule' ], [ 'global', 'Global' ], [ 'direct', 'Direct' ] ];
		var paint = function() {
			box.innerHTML = '';
			var list = uci.sections(CONF, 'schedule').slice().sort(function(a, b) { return (a.time || '').localeCompare(b.time || ''); });
			var accs = self.profiles().map(function(p) { return [ p['.name'], p.name || p['.name'] ]; });
			if (!list.length) box.appendChild(E('em', { 'class': 'tt-muted' }, 'No schedule yet. e.g. night account 00:00 until 06:00.'));
			list.forEach(function(sc) {
				var id = sc['.name'], act = sc.action || 'account';
				var tun = act === 'tunnel';
				var valSel = E('div', { 'class': 'tt-schwin' }, [
					tun ? select(sc.value === 'on' ? 'on' : 'off', [ [ 'off', 'Off' ], [ 'on', 'On only' ] ], function(v) { uci.set(CONF, id, 'value', v); })
						: select(sc.value || '', [ [ '', '— choose —' ] ].concat(act === 'policy' ? MODES : (act === 'routing' ? ROUTES : accs)), function(v) { uci.set(CONF, id, 'value', v); }),
					E('span', { 'class': 'tt-muted' }, 'until'),
					E('input', { 'class': 'cbi-input-text', 'type': 'time', 'value': tun ? (sc.end || '06:00') : (sc.end || ''), 'aria-label': 'Until',
						'title': tun ? 'End of the window' : 'Then back to the previous one. Empty = stays.',
						'change': function(ev) { uci.set(CONF, id, 'end', ev.target.value || (tun ? '06:00' : null)); } })
				]);
				box.appendChild(E('div', { 'class': 'tt-schr' }, [
					E('input', { 'class': 'cbi-input-text', 'type': 'time', 'value': sc.time || '00:00', 'aria-label': 'Time',
						'change': function(ev) { uci.set(CONF, id, 'time', ev.target.value); } }),
					select(sc.days || 'daily', DAYS, function(v) { uci.set(CONF, id, 'days', v); }),
					select(act, [ [ 'account', 'Use account' ], [ 'policy', 'Set mode' ], [ 'routing', 'Set routing' ], [ 'tunnel', 'Tunnel on/off' ] ], function(v) {
						uci.set(CONF, id, 'action', v);
						uci.set(CONF, id, 'value', v === 'tunnel' ? 'off' : '');
						if (v === 'tunnel' && !uci.get(CONF, id, 'end')) uci.set(CONF, id, 'end', '06:00');
						paint();
					}),
					valSel,
					select(sc.enabled === '0' ? '0' : '1', [ [ '1', 'On' ], [ '0', 'Off' ] ], function(v) { uci.set(CONF, id, 'enabled', v); }),
					button('Delete', 'remove', function() { uci.remove(CONF, id); paint(); })
				]));
			});
		};
		paint();
		return [ section('Schedule', [
			E('div', { 'class': 'tt-schr tt-schh' }, [ E('span', {}, 'Time'), E('span', {}, 'Days'), E('span', {}, 'Action'), E('span', {}, 'Account / mode / routing / tunnel'), E('span', {}, 'Status'), E('span', {}) ]),
			box,
			E('div', { 'class': 'tt-actions' }, [
				button('+ Add', 'add', function() { var sid = uci.add(CONF, 'schedule'); uci.set(CONF, sid, 'time', '00:00'); uci.set(CONF, sid, 'end', '06:00'); uci.set(CONF, sid, 'days', 'daily'); uci.set(CONF, sid, 'action', 'account'); uci.set(CONF, sid, 'enabled', '1'); paint(); }),
				button('Save', 'save', function() {
					self.commit(false).then(function(ok) {
						if (!ok) return;
						return ctl([ 'schedule-sync' ]).then(function(out) {
							ui.addNotification(null, E('p', 'Schedule saved.' + (/^ok [1-9]/.test(out || '') ? ' Tunnel on/off windows are set in cron.' : '')), 'info');
						});
					});
				})
			])
		], [ 'Account, mode or tunnel on/off by router time. Until = switch back. ', E('a', { 'href': 'https://github.com/' + REPO + '/blob/main/docs/GUIDE.md#schedule', 'target': '_blank', 'rel': 'noopener' }, 'How to use') ]) ];
	},

	renderConns: function() {
		var self = this, r = this.refs;
		r.cSum = E('div', { 'class': 'tt-csum' });
		r.cBody = E('div', { 'class': 'tt-ctab' }, E('em', { 'class': 'tt-muted' }, 'Loading…'));
		r.cFilter = E('input', { 'class': 'cbi-input-text', 'type': 'search', 'placeholder': 'Filter: device, site, account', 'aria-label': 'Filter connections',
			'input': function() { self.paintConns(); } });
		this.loadConns();
		return [ trows([ trow('Connections', 'Live connections, fastest first.', [ r.cFilter, r.cSum ], [ r.cBody ]) ]) ];
	},

	loadConns: function() {
		var self = this;
		if (this.connsBusy) return Promise.resolve();
		this.connsBusy = true;
		return ctlJSON([ 'conns' ]).then(function(c) { self.conns = c || {}; self.paintConns(); }).finally(function() { self.connsBusy = false; });
	},

	paintConns: function() {
		var r = this.refs, c = this.conns || {}, list = c.conns || [];
		if (!r.cBody) return;
		var q = (r.cFilter.value || '').trim().toLowerCase();
		var withRule = list.some(function(x) { return x.act || x.rule; });
		var actOf = function(x) { return x.act === 'Block' ? 'Blocked' : (x.act || ''); };
		if (!withRule) this.cAct = '';
		var fa = this.cAct || '';
		var rows = list.filter(function(x) {
			if (fa && actOf(x) !== fa) return false;
			if (!q) return true;
			return [ x.host, x.dst, x.account, x.rule, (x.devices || []).join(' ') ].join(' ').toLowerCase().indexOf(q) >= 0;
		});
		var per = {};
		list.forEach(function(x) { per[x.account || '—'] = (per[x.account || '—'] || 0) + 1; });
		var self = this, cur = r.cFilter.value.trim();
		r.cSum.innerHTML = '';
		try { var rad = getComputedStyle(r.cFilter).borderRadius; if (rad) r.cSum.style.setProperty('--tt-crad', rad); } catch (e) {}
		var chip = function(label, n, val) {
			var on = val === cur;
			return E('button', { 'type': 'button', 'class': 'tt-cchip' + (on ? ' on' : ''), 'aria-pressed': on ? 'true' : 'false',
				'title': val ? (on ? 'Show every connection' : 'Only ' + val) : 'Show every connection',
				'click': function() { r.cFilter.value = on ? '' : val; self.paintConns(); } }, [ E('span', {}, label), E('strong', {}, String(n)) ]);
		};
		if (withRule) {
			var achip = function(label, n, val) {
				var on = val === fa;
				return E('button', { 'type': 'button', 'class': 'tt-cchip' + (on ? ' on' : ''), 'aria-pressed': on ? 'true' : 'false',
					'title': val ? (on ? 'Show every connection' : 'Only ' + val) : 'Show every connection',
					'click': function() { self.cAct = on ? '' : val; self.paintConns(); } }, [ E('span', {}, label), E('strong', {}, String(n)) ]);
			};
			var pa = { Tunnel: 0, Direct: 0, Blocked: 0 };
			list.forEach(function(x) { var k = actOf(x); if (k in pa) pa[k]++; });
			r.cSum.appendChild(achip('All', list.length, ''));
			[ 'Tunnel', 'Direct', 'Blocked' ].forEach(function(k) { r.cSum.appendChild(achip(k, pa[k], k)); });
		} else {
			r.cSum.appendChild(chip('All', list.length, ''));
			Object.keys(per).sort().forEach(function(k) { r.cSum.appendChild(chip(k, per[k], k === '—' ? '' : k)); });
		}
		r.cBody.innerHTML = '';
		if ((c.state || '') === 'stopped' || !list.length) {
			r.cBody.appendChild(E('em', { 'class': 'tt-muted' }, list.length ? '' : 'No connections right now.'));
			return;
		}
		if (c.direct) r.cBody.appendChild(E('div', { 'class': 'tt-ss tt-cnote' }, 'Xray mode: no per-connection traffic.'));
		var head = E('div', { 'class': 'tt-crow tt-chead' + (withRule ? ' tt-crule' : '') }, [ E('span', {}, 'Device'), E('span', {}, 'Site'), E('span', {}, 'Account'), withRule ? E('span', {}, 'Rule') : '', E('span', {}, 'Speed'), E('span', {}, 'Total'), E('span', {}, 'Time') ]);
		var box = E('div', { 'class': 'tt-clist' }, [ head ]);
		rows.slice(0, 200).forEach(function(x) {
			var port = (x.dst || '').replace(/^.*:/, '');
			var site = x.host ? x.host + (port && port !== '443' && port !== '80' ? ':' + port : '') : (x.dst || '—');
			var spd = (x.rate_rx || x.rate_tx) ? [ E('span', { 'class': 'tt-dl' }, '↓ ' + fmtRate(x.rate_rx || 0)), ' ', E('span', { 'class': 'tt-ul' }, '↑ ' + fmtRate(x.rate_tx || 0)) ] : E('span', { 'class': 'tt-muted' }, 'idle');
			box.appendChild(E('div', { 'class': 'tt-crow' + (withRule ? ' tt-crule' : '') }, [
				E('span', { 'class': 'tt-cdev', 'title': (x.devices || []).join(', ') }, (x.devices && x.devices.length) ? x.devices.join(', ') : E('span', { 'class': 'tt-muted' }, x.dst === 'UDPGW' ? 'UDP via UDPGW' : '—')),
				E('span', { 'class': 'tt-csite', 'title': x.dst || '' }, [ E('span', { 'class': 'tt-cproto' }, (x.proto || '').toUpperCase()), ' ', site ]),
				E('span', { 'class': 'tt-cacc' + (x.account === 'Blocked' ? ' tt-bad' : '') }, x.account || '—'),
				withRule ? E('span', { 'class': 'tt-crl', 'title': x.act ? x.act + (x.rule ? ' · ' + x.rule : '') : '' }, x.act ? E('a', { 'href': '#',
					'class': 'tt-rk tt-rk-' + (x.act === 'Direct' ? 'd' : (x.act === 'Block' ? 'b' : 't')),
					'click': function(ev) { ev.preventDefault(); self.sub = 'rules'; self.show('settings'); } }, String(x.rule || x.act).replace(/^#\d+\s+/, '')) : '') : '',
				E('span', { 'class': 'tt-mono tt-cspd' }, x.rx < 0 ? '—' : spd),
				E('span', { 'class': 'tt-mono tt-ctot' }, x.rx < 0 ? '—' : fmtBytes((x.rx || 0) + (x.tx || 0))),
				E('span', { 'class': 'tt-mono tt-muted tt-cage' }, x.age != null ? fmtDur(x.age) : '—')
			]));
		});
		if (rows.length > 200) box.appendChild(E('div', { 'class': 'tt-ss' }, (rows.length - 200) + ' more not shown. Use the filter.'));
		if (!rows.length) box.appendChild(E('em', { 'class': 'tt-muted' }, 'Nothing matches the filter.'));
		r.cBody.appendChild(box);
		if (withRule) r.cBody.appendChild(E('div', { 'class': 'tt-note' }, 'Blocked rows stay for 1 minute so you can see what was stopped. Click a rule to open it in Settings › Rules.'));
	},

	renderLog: function() {
		var self = this;
		this.refs.log = E('div', { 'class': 'tt-logbox tall' });
		return [ trows([ trow('Log', 'Newest at the bottom. Debug shows raw replies.', [], [
			row('Level', select(this.get('log_level', 'info'), [ [ 'info', 'Info' ], [ 'debug', 'Debug (payload parts, raw replies)' ], [ 'error', 'Errors only' ] ], function(v) {
				self.set('log_level', v);
				self.commit('Log level saved (applies on the next restart).');
			})),
			row('Auto-scroll', checkbox(this.autoScroll !== false, function(v) { self.autoScroll = v; })),
			this.refs.log,
			E('div', { 'class': 'tt-actions' }, [
				button('Download log', 'action', function() {
					ctl([ 'log', '1000' ]).then(function(t) {
						var a = E('a', { 'href': URL.createObjectURL(new Blob([ t ], { type: 'text/plain' })), 'download': 'tomato-tunnel.log' });
						document.body.appendChild(a); a.click(); a.remove();
					});
				}),
				button('Clear', 'remove', function() { ctl([ 'clear-log' ]).then(function() { self.refs.lastLog = null; self.refs.logSize = null; self.refreshLog(); }); })
			])
		]) ]) ];
	},

	renderAbout: function() {
		var self = this;
		this.refs.updLog = E('textarea', { 'class': 'cbi-input-textarea tt-log', 'readonly': '', 'rows': '6', 'wrap': 'off', 'style': 'display:none' });
		this.refs.updInfo = E('div');
		this.paintUpdate();
		var g = function(o, d) { return self.get(o, d); };
		return [
			section('Update', [
				this.refs.updInfo,
				this.refs.updLog,
				row('Channel', select(g('update_channel', 'stable'), [ [ 'stable', 'Stable' ], [ 'beta', 'Beta (pre-release)' ] ], function(v) { self.set('update_channel', v); }), 'Checked once a day. Notice only, never installs by itself.'),
				E('div', { 'class': 'tt-actions' }, button('Save', 'save', function() { self.commit(); }))
			], 'Installs from GitHub. Settings are kept.'),
			section('Credits', [
				E('div', { 'class': 'tt-author' }, [
					E('div', { 'class': 'tt-authi' }, [
						E('span', { 'class': 'tt-authw' }, raw(LOCKUP_THEME)),
						E('span', { 'class': 'tt-ss' }, [ 'Made by ', E('a', { 'href': TG, 'target': '_blank', 'rel': 'noopener' }, '@dudulrealnofek'), ' · v' + this.version + ' · GPL-3.0' ]),
						E('span', { 'class': 'tt-ss' }, 'Bug reports and ideas are welcome in the group.')
					]),
					E('div', { 'class': 'tt-authb' }, [
						E('a', { 'class': 'btn cbi-button cbi-button-action', 'href': 'https://t.me/tfnuklir', 'target': '_blank', 'rel': 'noopener' }, 'Group'),
						E('a', { 'class': 'btn cbi-button cbi-button-neutral', 'href': 'https://github.com/' + REPO + '/blob/main/docs/GUIDE.md', 'target': '_blank', 'rel': 'noopener' }, 'Guide'),
						E('a', { 'class': 'btn cbi-button cbi-button-neutral', 'href': 'https://github.com/' + REPO, 'target': '_blank', 'rel': 'noopener' }, 'Source on GitHub')
					])
				])
			])
		];
	},

	zashURL: function() {
		var h = location.hostname, port = this.get('api_port', '9696'), sec = this.get('api_secret', '');
		var host = h.indexOf(':') >= 0 ? '[' + h + ']' : h;
		return 'http://' + host + ':' + port + '/ui/?hostname=' + encodeURIComponent(h) + '&port=' + encodeURIComponent(port) +
			'&secret=' + encodeURIComponent(sec) + '&label=' + encodeURIComponent('Tomato Tunnel') + '&disableUpgradeCore=1&disableTunMode=1#/proxies';
	},

	openZash: function() {
		if (!this.zash || !this.zash.installed) {
			ui.addNotification(null, E('p', 'Zashboard files are missing. Reinstall Tomato Tunnel.'), 'info');
			this.sub = 'zash';
			return this.show('settings');
		}
		if (this.get('api_enabled', '1') === '0') {
			ui.addNotification(null, E('p', 'Turn on the Clash API first: Settings › Zashboard.'), 'info');
			this.sub = 'zash';
			return this.show('settings');
		}
		window.open(this.zashURL(), '_blank', 'noopener');
	},

	renderZash: function() {
		var self = this, z = this.zash || {}, live = (this.st && this.st.state || 'stopped') !== 'stopped';
		var on = this.get('api_enabled', '1') !== '0';
		var sec = textInput(this.get('api_secret', ''), function(v) { self.set('api_secret', v.trim()); }, { 'type': 'password', 'class': 'cbi-input-text tt-mono', 'autocomplete': 'off', 'spellcheck': 'false', 'style': 'flex:1 1 auto;min-width:0;width:auto' });
		var eye = E('button', { 'class': 'btn cbi-button cbi-button-neutral', 'type': 'button', 'style': 'flex:0 0 auto;margin:0', 'click': function() {
			var show = sec.type === 'password'; sec.type = show ? 'text' : 'password'; eye.textContent = show ? 'Hide' : 'Show';
		} }, 'Show');
		var gen = E('button', { 'class': 'btn cbi-button cbi-button-neutral', 'type': 'button', 'style': 'flex:0 0 auto;margin:0', 'click': function() {
			var b = new Uint8Array(12);
			(window.crypto || window.msCrypto).getRandomValues(b);
			var v = Array.prototype.map.call(b, function(x) { return ('0' + x.toString(16)).slice(-2); }).join('');
			sec.value = v;
			self.set('api_secret', v);
		} }, 'New');
		var port = this.get('api_port', '9696');
		var url = 'http://' + location.hostname + ':' + port;
		var rows = [
			row('Clash API', checkbox(on, function(v) { self.set('api_enabled', v ? '1' : '0'); }), 'Lets Zashboard read live traffic, connections, rules and log. Off = no extra RAM.'),
			row('Listen on', select(this.get('api_listen', '0.0.0.0'), [ [ '0.0.0.0', 'LAN and router (0.0.0.0)' ], [ '127.0.0.1', 'This router only (127.0.0.1)' ] ], function(v) { self.set('api_listen', v); }),
				'WAN stays closed by the firewall.'),
			row('Port', textInput(port, function(v) { self.set('api_port', v.trim()); }, { 'inputmode': 'numeric', 'placeholder': '9696' })),
			row('Secret', E('div', { 'class': 'tt-inline' }, [ sec, eye, gen ]), 'Made on first start. Sent to Zashboard for you, no setup screen.'),
			row('Status', E('div', {}, [
				E('div', {}, on && live ? [ E('span', { 'class': 'tt-ok' }, 'API running · '), E('span', { 'class': 'tt-mono' }, url) ] : E('span', { 'class': 'tt-muted' }, on ? 'Starts with the tunnel.' : 'Clash API is off.')),
				E('div', { 'class': 'tt-actions' }, button('Open Zashboard', 'action', function() { self.openZash(); }))
			]), 'Opens already connected.')
		];
		return section('Zashboard', rows, 'Live dashboard for traffic, connections, rules and log. Built in' + (z.installed && z.installed !== 'installed' ? ' (Zashboard v' + z.installed + ')' : '') + '.');
	},

	paintUpdate: function() {
		var self = this, u = this.upd || {}, box = this.refs.updInfo;
		if (!box) return;
		box.innerHTML = '';
		box.appendChild(table(null, [
			[ E('strong', {}, 'Installed'), 'v' + (this.version || '?') ],
			[ E('strong', {}, 'Latest on GitHub'), u.latest ? E('span', { 'class': u.available ? 'tt-busy' : '' }, 'v' + u.latest + (u.prerelease ? ' (beta)' : '')) : '—' ],
			[ E('strong', {}, 'Checked'), u.error ? E('span', { 'class': 'tt-bad' }, u.error) : (u.checked ? new Date(u.checked * 1000).toLocaleString() : 'not yet') ]
		]));
		if (u.available && u.notes) {
			box.appendChild(E('h4', {}, "What's new in v" + u.latest));
			box.appendChild(E('textarea', { 'class': 'cbi-input-textarea tt-log', 'readonly': '', 'rows': '6', 'style': 'white-space:pre-wrap' }, u.notes));
		}
		var acts = E('div', { 'class': 'tt-actions' });
		if (u.available) acts.appendChild(button('Update to v' + u.latest, 'apply', function(ev) { self.doUpdate(ev.target); }));
		acts.appendChild(button('Check now', 'action', function(ev) {
			ev.target.disabled = true;
			ctlJSON([ 'update-check' ]).then(function(res) { self.upd = res || {}; self.paintUpdate(); }).finally(function() { ev.target.disabled = false; });
		}));
		if (u.page) acts.appendChild(E('a', { 'class': 'btn cbi-button cbi-button-neutral', 'href': u.page, 'target': '_blank', 'rel': 'noopener' }, 'Release page'));
		box.appendChild(acts);
	},

	doUpdate: function(btn) {
		var self = this;
		if (!confirm('Install v' + this.upd.latest + ' now? The tunnel restarts during the update.')) return;
		btn.disabled = true;
		this.updating = true;
		this.refs.updLog.style.display = '';
		this.refs.updLog.value = 'Starting…';
		return ctl([ 'update-install' ]).then(function(r) {
			if (/busy/.test(r)) {
				self.updating = false;
				btn.disabled = false;
				self.refs.updLog.value = 'An update is already running. Try again in a minute.';
				return;
			}
			return self.refreshUpdateLog();
		});
	},

	refreshUpdateLog: function() {
		var self = this;
		return ctl([ 'update-log' ]).then(function(t) {
			if (!self.refs.updLog) return;
			self.refs.updLog.value = t || 'Working…';
			if (/installed v|error:|up to date/.test(t || '')) {
				self.updating = false;
				if (/installed v/.test(t)) {
					self.refs.updLog.value += '\nReloading the page…';
					setTimeout(function() { location.reload(); }, 4000);
				}
			}
		});
	},

	handleSaveApply: null,
	handleSave: null,
	handleReset: null
});
