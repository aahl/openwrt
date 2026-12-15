'use strict';
'require view';
'require form';

return view.extend({
	render: function() {
		var m, s, o;

		m = new form.Map('sms-forward', '短信转发（企业微信）',
			'自动监听 ModemManager 收到的新短信，并转发到企业微信群机器人。');

		s = m.section(form.NamedSection, 'main', 'sms-forward', '基本设置');
		s.anonymous = false;
		s.addremove = false;

		o = s.option(form.Flag, 'enabled', '启用转发');
		o.rmempty = false;

		o = s.option(form.Value, 'webhook', '企微机器人 Key / Webhook');
		o.placeholder = '只填 key（如 693a91f6-...）或粘贴完整 webhook URL';
		o.description = '只填 key 时会自动补全为 https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<key>';
		o.rmempty = true;

		o = s.option(form.Value, 'device_name', '设备备注名');
		o.default = 'MiFi';
		o.placeholder = 'MiFi';
		o.description = '显示在每条推送消息的标题前缀中';

		o = s.option(form.Value, 'poll_interval', '轮询间隔（秒）');
		o.datatype = 'and(uinteger,min(5))';
		o.default = '15';
		o.placeholder = '15';

		o = s.option(form.Flag, 'delete_after', '转发后删除短信');
		o.description = '转发成功后自动删除 SIM/Modem 中的该条短信，防止短信存满';
		o.rmempty = false;

		return m.render();
	}
});
