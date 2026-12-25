package controllers

import (
	"PrometheusAlert/models"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/astaxie/beego"
	"github.com/astaxie/beego/logs"
	"github.com/nyaruka/phonenumbers"
)

var (
	twilioAccount = regexp.MustCompile("^AC[0-9a-fA-F]{32}$")
	twilioNumber  = regexp.MustCompile("^[+][1-9][0-9]{1,14}$")
	twilioCaller  = regexp.MustCompile("^[+][1-9][0-9]{7,14}$")
	twilioHTTP    = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

type twilioConfig struct{ sid, token, from, to, language, countries string }

func PostTwilioPhoneCall(message, phone, logsign string) string {
	if beego.AppConfig.String("open-twilio") != "1" {
		return "Twilio failed: 请先启用 open-twilio"
	}
	get := func(key string) string { return strings.TrimSpace(beego.AppConfig.String(key)) }
	cfg := twilioConfig{
		sid: get("TWILIO_ACCOUNT_SID"), token: get("TWILIO_AUTH_TOKEN"),
		from: get("TWILIO_FROM"), to: get("TWILIO_TO"),
		language: get("TWILIO_LANGUAGE"), countries: get("TWILIO_ALLOWED_COUNTRIES"),
	}
	result := cfg.send(twilioHTTP, message, phone)
	if strings.Contains(result, "failed") {
		logs.Error(logsign, "[twilio]", result)
	} else {
		logs.Info(logsign, "[twilio]", result)
	}
	return result
}

func twilioCountries(raw string) (map[string]bool, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "CA,US"
	}
	supported := phonenumbers.GetSupportedRegions()
	countries := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		code := strings.ToUpper(strings.TrimSpace(item))
		if len(code) != 2 || !supported[code] {
			return nil, fmt.Errorf("TWILIO_ALLOWED_COUNTRIES 仅支持逗号分隔的两位国家或地区代码，例如 CA,US,GB")
		}
		countries[code] = true
	}
	return countries, nil
}

// Check the numbering plan, including shared calling codes such as +1.
func validateTwilioTarget(n string, countries map[string]bool) error {
	if !twilioNumber.MatchString(n) {
		return fmt.Errorf("请使用 E.164 国际号码，URL 中的 + 应编码为 %%2B")
	}
	number, err := phonenumbers.Parse(n, "")
	if err != nil || !phonenumbers.IsValidNumber(number) || phonenumbers.Format(number, phonenumbers.E164) != n {
		return fmt.Errorf("无效的国际电话号码")
	}
	region := phonenumbers.GetRegionCodeForNumber(number)
	if !countries[region] {
		return fmt.Errorf("被叫地区 %s 未列入 TWILIO_ALLOWED_COUNTRIES", region)
	}
	return nil
}

// A nonempty TWILIO_TO also restricts webhook targets to the configured list.
func (c twilioConfig) send(client *http.Client, message, phone string) string {
	if !twilioAccount.MatchString(c.sid) || c.token == "" || !twilioCaller.MatchString(c.from) {
		return "Twilio failed: 请检查 Account SID、Auth Token 和主叫号码"
	}
	if c.language == "" {
		c.language = "en-US"
	}
	if c.language != "en-US" && c.language != "fr-CA" && c.language != "zh-CN" {
		return "Twilio failed: 不支持的播报语言"
	}
	countries, err := twilioCountries(c.countries)
	if err != nil {
		return "Twilio failed: " + err.Error()
	}
	allowed := map[string]bool{}
	if c.to != "" {
		for _, n := range strings.Split(c.to, ",") {
			n = strings.TrimSpace(n)
			if err := validateTwilioTarget(n, countries); err != nil {
				return "Twilio failed: TWILIO_TO " + err.Error()
			}
			allowed[n] = true
		}
	}
	if phone == "" && c.to == "" {
		return "Twilio failed: 请通过 phone 指定接收号码"
	}
	if phone == "" {
		phone = c.to
	}
	var targets []string
	seen := map[string]bool{}
	for _, n := range strings.Split(phone, ",") {
		n = strings.TrimSpace(n)
		if len(allowed) == 0 {
			if err := validateTwilioTarget(n, countries); err != nil {
				return "Twilio failed: " + err.Error()
			}
		}
		if len(allowed) > 0 && !allowed[n] {
			return "Twilio failed: 目标号码不在 TWILIO_TO 白名单中"
		}
		if !seen[n] {
			targets = append(targets, n)
			seen[n] = true
		}
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return "Twilio failed: 播报内容为空"
	}
	var body strings.Builder
	fmt.Fprintf(&body, "<Response><Say language=\"%s\">", c.language)
	if err := xml.EscapeText(&body, []byte(message)); err != nil {
		return "Twilio failed: 无法编码播报内容"
	}
	body.WriteString("</Say></Response>")
	if body.Len() > 4000 {
		return "Twilio failed: 请缩短模板，TwiML 超过 4000 字节"
	}
	results := make([]string, 0, len(targets))
	for _, n := range targets {
		models.AlertToCounter.WithLabelValues("twilio").Inc()
		results = append(results, "****"+n[len(n)-4:]+" "+c.call(client, n, body.String()))
	}
	return strings.Join(results, " / ")
}

func (c twilioConfig) call(client *http.Client, to, twiml string) string {
	form := url.Values{"From": {c.from}, "To": {to}, "Twiml": {twiml}}
	endpoint := "https://api.twilio.com/2010-04-01/Accounts/" + c.sid + "/Calls.json"
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "failed: 请求创建失败"
	}
	req.SetBasicAuth(c.sid, c.token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "failed: 网络错误，受理状态未知"
	}
	defer resp.Body.Close()
	var result struct {
		Sid    string
		Code   int
		Status string
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result)
	if resp.StatusCode/100 != 2 || result.Status == "failed" {
		return fmt.Sprintf("failed: HTTP %d (Twilio code %d)", resp.StatusCode, result.Code)
	}
	if err != nil || !strings.HasPrefix(result.Sid, "CA") {
		return "failed: 响应异常，受理状态未知"
	}
	return "Twilio 已受理 " + result.Sid
}
