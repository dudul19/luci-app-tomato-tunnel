'use strict';
'require view';
'require fs';
'require ui';
'require uci';
'require rpc';
'require poll';

var CTL = '/usr/libexec/tomato-tunnel/ctl';

return view.extend({
	__init__: function() {
		var vp = document.getElementById('view');
		if (vp) vp.replaceChildren(E('div', { 'class': 'spinning' }, _('Loading view…')));
		fs.exec(CTL, [ 'ui-ver' ]).then(function(r) { return ((r && r.stdout) || '').trim(); }).catch(function() { return ''; }).then(function(v) {
			window.TT_UI_VER = v || String(Date.now());
			return L.Request.get(L.resource('tomato-tunnel/app.js') + '?v=' + encodeURIComponent(window.TT_UI_VER), { cache: true });
		}).then(function(res) {
			if (!res.ok) throw new Error('HTTP ' + res.status + ' while loading app.js');
			var make = new Function('window', 'document', 'L', 'view', 'fs', 'ui', 'uci', 'rpc', 'poll', res.text() + '\n//# sourceURL=' + res.url);
			var App = make(window, document, L, view, fs, ui, uci, rpc, poll);
			new App();
		}).catch(function(e) {
			if (vp) vp.replaceChildren(E('pre', { 'class': 'alert-message error' }, 'Tomato Tunnel: ' + e.message));
		});
	}
});
