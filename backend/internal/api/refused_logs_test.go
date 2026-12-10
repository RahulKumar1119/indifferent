package api

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

// Both kinds of 403 a browser can get from a "make something" or a sign-in
// request are logged, so a cluster of them can be traced (#403). The lines
// carry the path and, for an origin, only its scheme and host: never a body,
// a cookie, an email address or anything else the client sent.

func captureRefusalLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func TestEmailGate_LogsEachRefusalWithUserAndPathOnly(t *testing.T) {
	e := newVerifyEnv(t)
	e.profile("u1", "secret-person@example.com", ptr(false))
	logs := captureRefusalLog(t)
	resp := e.call("POST", "/story-plans", generateTestToken("u1"), `{"story":"a private story about a lighthouse"}`)
	if resp.StatusCode != 403 {
		t.Fatalf("got %d %s", resp.StatusCode, resp.Body)
	}
	out := logs.String()
	if !strings.Contains(out, "email_gate_refused user=u1 method=POST path=/story-plans") {
		t.Fatalf("no refusal line: %q", out)
	}
	for _, leak := range []string{"secret-person", "lighthouse", "Bearer"} {
		if strings.Contains(out, leak) {
			t.Fatalf("the log contains %q: %s", leak, out)
		}
	}
}

func TestEmailGate_LogsNothingForAConfirmedAccount(t *testing.T) {
	e := newVerifyEnv(t)
	e.profile("u2", "u2@example.com", ptr(true))
	logs := captureRefusalLog(t)
	e.call("POST", "/story-plans", generateTestToken("u2"), `{}`)
	if strings.Contains(logs.String(), "email_gate_refused") {
		t.Fatalf("a confirmed account was logged as refused: %s", logs.String())
	}
}

func TestOriginRefusal_LogsOnlyTheSchemeAndHost(t *testing.T) {
	cases := map[string]string{
		"https://www.indifferent.fun": "origin=https://www.indifferent.fun",
		"HTTPS://Evil.Example:8443":   "origin=https://evil.example:8443",
		"null":                        "origin=null",
		"not a url\nForged: line":     "origin=invalid",
		"https://evil.example/path?token=SECRET-TOKEN-42": "origin=https://evil.example",
	}
	for origin, want := range cases {
		logs := captureRefusalLog(t)
		h := newTestHandler()
		resp := call(h, "POST", "/auth/refresh", "", map[string]string{"Cookie": "indifferent_rt=COOKIE-VALUE-7", "Origin": origin})
		if resp.StatusCode != 403 {
			t.Fatalf("%q: got %d", origin, resp.StatusCode)
		}
		out := logs.String()
		if !strings.Contains(out, "origin_refused path=/auth/refresh "+want+"\n") {
			t.Errorf("%q: want %q in %q", origin, want, out)
		}
		for _, leak := range []string{"COOKIE-VALUE-7", "SECRET-TOKEN-42", "Forged"} {
			if strings.Contains(out, leak) {
				t.Errorf("%q: the log contains %q", origin, leak)
			}
		}
	}
}

func TestOriginRefusal_LogsNothingForOurOriginOrNone(t *testing.T) {
	for _, headers := range []map[string]string{
		{"Cookie": "indifferent_rt=x", "Origin": allowedOrigin},
		{"Cookie": "indifferent_rt=x"},
	} {
		logs := captureRefusalLog(t)
		call(newTestHandler(), "POST", "/auth/refresh", "", headers)
		if strings.Contains(logs.String(), "origin_refused") {
			t.Errorf("%v: logged as refused: %s", headers, logs.String())
		}
	}
}
