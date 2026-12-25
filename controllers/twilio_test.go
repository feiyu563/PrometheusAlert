package controllers

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type twilioTransport func(*http.Request) (*http.Response, error)

func (f twilioTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTwilioCalls(t *testing.T) {
	const ca = "+14165550101"
	const us = "+12125550102"
	cfg := twilioConfig{sid: "AC" + strings.Repeat("a", 32), token: "secret", from: "+14155550100", to: ca + "," + us + "," + ca}
	var calls []string
	client := &http.Client{Transport: twilioTransport(func(r *http.Request) (*http.Response, error) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != cfg.sid || pass != cfg.token || r.Method != "POST" || r.URL.String() != "https://api.twilio.com/2010-04-01/Accounts/"+cfg.sid+"/Calls.json" {
			t.Fatal("unexpected request")
		}
		if r.PostFormValue("From") != cfg.from || r.PostFormValue("Twiml") != `<Response><Say language="en-US">A &amp; &lt;Dial&gt;</Say></Response>` {
			t.Fatal(r.PostForm)
		}
		to := r.PostFormValue("To")
		calls = append(calls, to)
		status, body := 201, `{"sid":"CA123","status":"queued"}`
		if to == ca {
			status, body = 400, `{"code":21211,"message":"secret"}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for _, phone := range []string{ca + ",+12125550103", "+8613800000000", ca + ",", "14165550101"} {
		if result := cfg.send(client, "A & <Dial>", phone); !strings.Contains(result, "failed") {
			t.Fatal(result)
		}
	}
	if len(calls) != 0 {
		t.Fatal("invalid batch dialed")
	}
	result := cfg.send(client, "A & <Dial>", "")
	if strings.Join(calls, ",") != ca+","+us || !strings.Contains(result, "21211") || !strings.Contains(result, "CA123") || strings.Contains(result, "secret") || strings.Contains(result, ca) {
		t.Fatal(calls, result)
	}
	calls = nil
	result = cfg.send(client, "A & <Dial>", us)
	if strings.Join(calls, ",") != us || strings.Contains(result, "failed") {
		t.Fatal(calls, result)
	}

	cfg.to = ""
	calls = nil
	for _, phone := range []string{"", "+1", "14165550101", us + ",+1", "+8613800000000"} {
		if result := cfg.send(client, "A & <Dial>", phone); !strings.Contains(result, "failed") {
			t.Fatal(result)
		}
	}
	if len(calls) != 0 {
		t.Fatal("invalid target dialed", calls)
	}
	result = cfg.send(client, "A & <Dial>", us)
	if strings.Join(calls, ",") != us || strings.Contains(result, "failed") {
		t.Fatal(calls, result)
	}
	calls = nil
	cfg.send(client, "A & <Dial>", us+","+ca+","+us)
	if strings.Join(calls, ",") != us+","+ca {
		t.Fatal(calls)
	}
}

func TestTwilioCountryPolicy(t *testing.T) {
	const ca = "+14165550101"
	const us = "+12125550102"
	const gb = "+442079460018"
	const bs = "+12423651234"
	for _, tc := range []struct{ name, countries, to, phone, want string }{
		{"default CA", "", "", ca, "CAoffline"},
		{"default US", " ", "", us, "CAoffline"},
		{"blocked UK", "", "", gb, "地区 GB"},
		{"shared prefix Bahamas", "", "", bs, "地区 BS"},
		{"allow Bahamas", "BS", "", bs, "CAoffline"},
		{"CA excludes US", "CA", "", us, "地区 US"},
		{"US excludes CA", "US", "", ca, "地区 CA"},
		{"custom UK", " ca, gb ", "", gb, "CAoffline"},
		{"default target", "GB", gb, "", "CAoffline"},
		{"restricted default", "CA", gb, "", "地区 GB"},
		{"number whitelist", "CA,GB", ca, gb, "TWILIO_TO"},
		{"batch rejected", "CA", "", ca + "," + gb, "地区 GB"},
		{"invalid code", "CA,ZZ", "", ca, "两位"},
		{"empty item", "CA,", "", ca, "两位"},
		{"wildcard", "*", "", ca, "两位"},
		{"noncanonical", "GB", "", "+4402079460018", "无效"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := twilioConfig{sid: "AC" + strings.Repeat("a", 32), token: "offline", from: ca, to: tc.to, countries: tc.countries}
			calls := 0
			client := &http.Client{Transport: twilioTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("{\"sid\":\"CAoffline\"}"))}, nil
			})}
			result := cfg.send(client, "test", tc.phone)
			wantCalls := 0
			if tc.want == "CAoffline" {
				wantCalls = 1
			}
			if !strings.Contains(result, tc.want) || calls != wantCalls {
				t.Fatalf("result=%q calls=%d", result, calls)
			}
		})
	}
}
