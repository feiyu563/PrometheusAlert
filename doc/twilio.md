# Twilio 电话告警（国际号码）

重新构建并部署服务及 views 目录。在系统配置中展开 Twilio 电话，填写账号、令牌、主叫和接收号码，保存后启用。也可在 conf/app.conf 中配置，系统页面已保存的同名值优先。令牌留空时保留原值，不会在页面回显。请保护配置文件、数据库和告警接口，限制调用来源和频率。

```ini
open-twilio=1
TWILIO_ACCOUNT_SID=AC替换为实际账户SID
TWILIO_AUTH_TOKEN=替换为实际令牌
TWILIO_FROM=+14155550100
TWILIO_TO=
TWILIO_ALLOWED_COUNTRIES=CA,US
TWILIO_LANGUAGE=en-US
```

以上号码为虚构示例。主叫请用账号可用的语音号码。TWILIO_TO 可省略或留空，此时允许通过 phone 动态指定号码，请限制接口访问来源。填写 TWILIO_TO 后才启用白名单和默认列表，号码使用 E.164 格式，例如 +14165550101。+1 覆盖多个国家和地区，请在 [Twilio 地区拨号权限](https://www.twilio.com/docs/voice/api/dialing-permissions-resources) 中仅开启需要的地区。测试页需要填写 TWILIO_TO，会真实拨打整个列表。

## 被叫地区限制

TWILIO_ALLOWED_COUNTRIES 只限制被叫号码，主叫号码无需改动。留空或未配置时仅允许加拿大和美国。使用两位地区代码，例如 CA,US,GB 允许加拿大、美国和英国。大小写均可，不支持星号。配置包含无效代码时拒绝发送。地区由号码分配规则判断，不代表用户当前所在地。共享区号的其他地区需要单独授权。

所有目标在拨号前统一校验，任一号码无效或地区未获允许时整批拒绝。Web 保存的值优先于文件配置。修改文件后请重启服务。

## Alertmanager

新建名为 twiliodh 的 Prometheus 模板，类型选 Twilio 电话。可用以下纯文本内容。语言可选 en-US、fr-CA、zh-CN，需自行匹配模板语言，不自动翻译。

```gotemplate
{{range .alerts}}Alert {{.labels.alertname}} is {{.status}}. {{.annotations.summary}}. {{end}}
```

将对应路径拼接到服务地址。URL 中的加号要写成 %2B，页面输入框直接填写 +1 号码。

| 用途 | Webhook 路径 |
| --- | --- |
| 仅加拿大示例号码 | /prometheusalert?type=twilio&tpl=twiliodh&split=false&phone=%2B14165550101 |
| 仅美国示例号码 | /prometheusalert?type=twilio&tpl=twiliodh&split=false&phone=%2B12125550102 |
| 已配置 TWILIO_TO 且模板目标为空时拨打默认列表 | /prometheusalert?type=twilio&tpl=twiliodh&split=false |

phone 优先于模板目标，多个号码用英文逗号分隔。单次发送会去重，缺少目标或号码格式错误时不拨打。启用白名单后，任一号码不在列表中则整批拒绝。split=false 按整批渲染并跳过项目内部路由。若需要按标签分流，可在 Alertmanager 分别选择上面两个接收地址，或在项目内以其他通道为原始目标，开启默认拆分并添加两条 Twilio 路由，分别匹配 country=CA 和 country=US，目标填写各自号码。项目内部路由会追加发送，原始目标也会收到通知。

[Twilio Calls API](https://www.twilio.com/docs/voice/api/call-resource) 返回受理结果及 Call SID。接听状态请在 Twilio 通话日志核实。网络超时后请先核对通话日志，避免重复拨打。