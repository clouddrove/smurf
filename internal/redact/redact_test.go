package redact

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	cases := []struct {
		name        string
		input       string
		wantAbsent  []string
		wantPresent string
	}{
		{
			name:        "github token",
			input:       "failed to push: authentication with ghp_1234567890abcdefABCDEF1234567890 failed",
			wantAbsent:  []string{"ghp_1234567890abcdefABCDEF1234567890"},
			wantPresent: "[REDACTED]",
		},
		{ // #nosec G101 -- an example from the AWS documentation
			name:        "aws access key",
			input:       "invalid credentials for AKIAIOSFODNN7EXAMPLE in region us-east-1",
			wantAbsent:  []string{"AKIAIOSFODNN7EXAMPLE"},
			wantPresent: "[REDACTED]",
		},
		{
			name:        "bearer token",
			input:       "request failed with header Authorization: Bearer abc123.def456-ghi789",
			wantAbsent:  []string{"Bearer abc123.def456-ghi789"},
			wantPresent: "[REDACTED]",
		},
		{
			name:        "password assignment unquoted",
			input:       "connection string db://user:pass@host?password=SuperSecret123 failed",
			wantAbsent:  []string{"SuperSecret123"},
			wantPresent: "[REDACTED]",
		},
		{
			name:        "password assignment quoted",
			input:       `config error: password="super secret value" is invalid`,
			wantAbsent:  []string{"super secret value"},
			wantPresent: "[REDACTED]",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Secrets(tc.input)
			for _, absent := range tc.wantAbsent {
				if strings.Contains(got, absent) {
					t.Errorf("Secrets(%q) = %q, still contains secret %q", tc.input, got, absent)
				}
			}
			if !strings.Contains(got, tc.wantPresent) {
				t.Errorf("Secrets(%q) = %q, want it to contain %q", tc.input, got, tc.wantPresent)
			}
		})
	}
}

func TestRedact_LeavesNormalTextAlone(t *testing.T) {
	input := "Error: connection refused to api.example.com, retry after checking your kubeconfig"
	got := Secrets(input)
	if got != input {
		t.Errorf("Secrets(%q) = %q, want unchanged text", input, got)
	}
}

// assertRedacted checks that every secret is gone and a placeholder is left.
func assertRedacted(t *testing.T, input string, secrets ...string) {
	t.Helper()
	got := Secrets(input)
	for _, secret := range secrets {
		if strings.Contains(got, secret) {
			t.Errorf("Secrets(%q) = %q, still contains secret %q", input, got, secret)
		}
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Errorf("Secrets(%q) = %q, want it to contain [REDACTED]", input, got)
	}
}

// TestRedact_GitHubTokenPrefixes covers the token types GitHub issues beyond
// the classic ghp_: OAuth, server-to-server, user-to-server, refresh, and the
// fine-grained PAT, whose body also contains underscores.
func TestRedact_GitHubTokenPrefixes(t *testing.T) {
	tokens := []string{
		"ghp_1234567890abcdefABCDEF1234567890",
		"gho_16C7e42F292c6912E7710c838347Ae178B4a",
		"ghs_1234567890abcdefABCDEF1234567890",
		"ghu_1234567890abcdefABCDEF1234567890",
		"ghr_1234567890abcdefABCDEF1234567890",
		"github_pat_11ABCDEFG0abcdefGHIJKL_mnopQRSTUV12345",
	}

	for _, token := range tokens {
		t.Run(token[:strings.Index(token, "_")+1], func(t *testing.T) {
			assertRedacted(t, "authentication with "+token+" failed", token)
		})
	}
}

// TestRedact_CredentialAssignments covers password=, token= and secret=, in
// both quoted and unquoted form. The quoted case matters most: the value holds
// spaces, so a pattern that stopped at the first space would leave the rest of
// the secret in the text sent upstream.
func TestRedact_CredentialAssignments(t *testing.T) {
	for _, key := range []string{"password", "token", "secret", "PASSWORD", "Token", "SECRET"} {
		t.Run(key+" unquoted", func(t *testing.T) {
			assertRedacted(t, "operation failed: "+key+"=hunter2hunter2 rejected", "hunter2hunter2")
		})
		t.Run(key+" quoted", func(t *testing.T) {
			assertRedacted(t, `config error: `+key+`="a b c value" is invalid`, "a b c value")
		})
	}
}

// syntheticJWT builds a JWT-shaped string at run time. Written out as a
// literal it tripped GitHub secret scanning (alert 2 on this repo) purely on
// shape, even though nothing here is a credential: the payload is {"sub":"1"}
// and the signature is eight characters where HS256 needs forty-three.
// Assembling it keeps the test honest without leaving token-shaped bait in the
// source for a scanner, or a reader, to trip over.
func syntheticJWT() string {
	seg := func(s string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(s))
	}
	return seg(`{"alg":"HS256"}`) + "." + seg(`{"sub":"1"}`) + ".aBc-_123"
}

// TestRedact_BearerTokens covers base64 and base64url payloads. The character
// class previously stopped at the first + or /, so the tail of a token was
// sent upstream in the clear.
func TestRedact_BearerTokens(t *testing.T) {
	for name, tc := range map[string]struct {
		input   string
		secrets []string
	}{
		"base64 with plus slash and padding": {
			"Authorization: Bearer aGVsbG8+d29ybGQ/dGhpcw==",
			[]string{"aGVsbG8", "d29ybGQ", "dGhpcw"},
		},
		"jwt": {
			"rejected Authorization: Bearer " + syntheticJWT(),
			[]string{"eyJzdWIiOiIxIn0", "aBc-_123"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			assertRedacted(t, tc.input, tc.secrets...)
		})
	}
}

// TestRedact_LeavesLegitimateTextAlone guards the other direction. Broadening
// the patterns to token= and secret= risks eating ordinary error text, so
// these strings must survive untouched: they mention the keywords, or look
// token-shaped, without being credential assignments.
func TestRedact_LeavesLegitimateTextAlone(t *testing.T) {
	inputs := []string{
		"Error: the secret my-tls-cert was not found in namespace default",
		"failed to create token review for service account default",
		"github_actions runner is offline",
		"error parsing password policy document",
		"ghost_writer_test failed",
	}

	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			if got := Secrets(input); got != input {
				t.Errorf("Secrets(%q) = %q, want unchanged text", input, got)
			}
		})
	}
}

// TestRedact_BearerOverRedactsByDesign pins a known false positive. The Bearer
// pattern takes everything up to whitespace, so the prose "Bearer
// authentication" is masked too. That predates the widening of the character
// class in this change and is left as is deliberately: for a redactor, masking
// a word that was not a secret costs a little context in the AI prompt, while
// missing one leaks a credential to a third party. Failing closed is the right
// trade. This test exists so the behaviour is a decision, not a surprise.
func TestRedact_BearerOverRedactsByDesign(t *testing.T) {
	got := Secrets("Bearer authentication is required but no header was supplied")
	want := "[REDACTED] is required but no header was supplied"
	if got != want {
		t.Errorf("Secrets() = %q, want %q", got, want)
	}
}

// Each of these reached job summaries or JSON output unmasked.
func TestSecrets_ShapesSeenInToolErrors(t *testing.T) {
	const secret = "hunter2hunter2"
	for name, input := range map[string]string{
		"yaml":              "values: password: " + secret + " is invalid",
		"json":              `{"password": "` + secret + `"}`,
		"json escaped":      `body {\"db_password\":\"` + secret + `\"}`,
		"json camel case":   `{"clientSecret":"` + secret + `"}`,
		"quoted with quote": `password="a\"` + secret + `"`,
		"env":               "AWS_SECRET_ACCESS_KEY=" + secret,
		"api key":           "api_key: " + secret,
		"url":               "dial postgres://admin:" + secret + "@db:5432/app failed",
		"private key":       "-----BEGIN RSA PRIVATE KEY-----\n" + secret + "\n-----END RSA PRIVATE KEY-----",
		"cut private key":   "-----BEGIN PRIVATE KEY-----\n" + secret,
	} {
		t.Run(name, func(t *testing.T) { assertRedacted(t, input, secret) })
	}
	assertRedacted(t, "denied for ASIAIOSFODNN7EXAMPLE", "ASIAIOSFODNN7EXAMPLE")
}

// Masking the useful part of an error would defeat the point of showing it.
func TestSecrets_KeepsOrdinaryErrors(t *testing.T) {
	for _, input := range []string{
		`secret "db-credentials" not found`,
		"unexpected token: } at line 3",
		"couldn't find key DB_HOST in Secret prod/api",
		"Get \"https://ghcr.io:443/v2/\": dial tcp: i/o timeout",
		"image ghcr.io/acme/api:v2@sha256:abc does not exist",
		"configmap: access denied: requires secrets/get",
	} {
		if got := Secrets(input); got != input {
			t.Errorf("Secrets(%q) = %q, want it unchanged", input, got)
		}
	}
}

func TestSecrets_OtherProviders(t *testing.T) {
	body := strings.Repeat("aB3", 12) // assembled, so that secret scanners stay quiet
	for name, secret := range map[string]string{
		"gitlab": "glpat-" + body, "npm": "npm_" + body, "docker hub": "dckr_pat_" + body,
		"slack": "xoxb-" + body, "vault": "hvs." + body, "openai": "sk-" + body,
		"openai project": "sk-proj-" + body, "anthropic": "sk-ant-api03-" + body, "jwt": syntheticJWT(),
	} {
		t.Run(name, func(t *testing.T) { assertRedacted(t, "login with "+secret+" failed", secret) })
	}
	for name, input := range map[string]string{
		"basic header":  "Authorization: Basic hunter2==",
		"flag":          "exit status 1: docker login --password hunter2 ghcr.io",
		"quoted flag":   `run --db-password "my hunter2" now`,
		"client secret": "client_secret: hunter2",
		"single quotes": "password='my hunter2'",
		"yaml quotes":   "password: 'my hunter2'",
	} {
		t.Run(name, func(t *testing.T) { assertRedacted(t, input, "hunter2") })
	}
}

func TestSecrets_KeepsNamesAndDigests(t *testing.T) {
	for _, input := range []string{
		"image ghcr.io/acme/api@sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 not found",
		"commit 46a05661f0c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5 failed",
		"flag --password is required",
		"unknown flag: --token\nUsage: 3 commands",
		"flag needs an argument: --token",
		"use --password-stdin instead of --password here",
		"server requires basic authentication",
		"unexpected token: '}'",
		"db-secret: not found",
		"pod task-runner-7d9f8b6c5d-x2x4z in namespace sk-prod is not ready",
		"npm_config_cache is not writable",
	} {
		if got := Secrets(input); got != input {
			t.Errorf("Secrets(%q) = %q, want it unchanged", input, got)
		}
	}
}
