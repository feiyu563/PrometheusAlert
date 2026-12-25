package controllers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"PrometheusAlert/models"
	"github.com/astaxie/beego"
	"github.com/astaxie/beego/context"
)

// Exercise the webhook and template with an in-memory transport. No network or database required.
func TestTwilioWebhookOffline(t *testing.T) {
	oldHTTP, oldTemplates := twilioHTTP, GlobalPrometheusAlertTpl
	t.Cleanup(func() { twilioHTTP, GlobalPrometheusAlertTpl = oldHTTP, oldTemplates })
	var calls int
	twilioHTTP = &http.Client{Transport: twilioTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		to, xml := r.PostFormValue("To"), r.PostFormValue("Twiml")
		t.Logf("Offline simulated call to %s: %s", to, xml)
		if to != "+14165550101" || xml != `<Response><Say language="en-US">Alert: HighCPU. CPU above 90%. Alert: DiskFull. Check disk.</Say></Response>` {
			t.Fatalf("unexpected simulated call: %s %s", to, xml)
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"sid":"CAoffline","status":"queued"}`))}, nil
	})}
	for key, value := range map[string]string{
		"open-twilio": "1", "TWILIO_ACCOUNT_SID": "AC" + strings.Repeat("a", 32), "TWILIO_AUTH_TOKEN": "offline-test",
		"TWILIO_FROM": "+14155550100", "TWILIO_TO": "", "TWILIO_LANGUAGE": "en-US", "AlertRecord": "0",
	} {
		k, prev := key, beego.AppConfig.String(key)
		t.Cleanup(func() { beego.AppConfig.Set(k, prev) })
		if err := beego.AppConfig.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	GlobalPrometheusAlertTpl = []*models.PrometheusAlertDB{{Tplname: "twiliodh", Tpltype: "twilio", Tpluse: "Prometheus", Tpl: `{{range .alerts}}Alert: {{.labels.alertname}}. {{.annotations.summary}} {{end}}`}}
	const payload = `{"status":"firing","alerts":[{"labels":{"alertname":"HighCPU"},"annotations":{"summary":"CPU above 90%."}},{"labels":{"alertname":"DiskFull"},"annotations":{"summary":"Check disk."}}]}`
	for _, phone := range []string{"%2B14165550101", "%2B1", ""} {
		req := httptest.NewRequest(http.MethodPost, "/prometheusalert?type=twilio&tpl=twiliodh&split=false&phone="+phone, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		ctx := context.NewContext()
		ctx.Reset(w, req)
		ctx.Input.RequestBody = []byte(payload)
		ctrl := new(PrometheusAlertController)
		ctrl.Init(ctx, "PrometheusAlertController", "PrometheusAlert", ctrl)
		ctrl.PrometheusAlert()
		want := "failed"
		if phone == "%2B14165550101" {
			want = "CAoffline"
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) || calls != 1 {
			t.Fatalf("phone=%q response=%s calls=%d", phone, w.Body.String(), calls)
		}
	}
}
