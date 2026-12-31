// Package redact masks credentials in text before it leaves the machine: to an
// AI provider, a GitHub job summary or annotation, or JSON output.
package redact

import "regexp"

// credentialKey matches a name that usually holds a credential.
const credentialKey = `[a-z0-9_-]*(password|passwd|token|secret|api[_-]?key|access[_-]?key|private[_-]?key)[a-z0-9_-]*` // #nosec G101 -- a pattern, not a credential

// yamlKey matches a name whose unquoted "key: value" form is masked. It leaves
// out plain "token" and "secret", which are common in ordinary error text such
// as "unexpected token: }".
const yamlKey = `[a-z0-9_-]*(password|passwd|api[_-]?key|access[_-]?key|private[_-]?key|client[_-]?secret|secret_key|(access|auth|refresh|id)_token)[a-z0-9_-]*` // #nosec G101 -- a pattern, not a credential

// redactionPatterns matches common secret shapes so they are never sent to the
// AI provider. The set is intentionally conservative to avoid mangling
// legitimate error text: it keys off recognisable token prefixes and explicit
// credential assignments rather than trying to spot high-entropy strings.
var redactionPatterns = []*regexp.Regexp{
	// GitHub fine-grained personal access tokens, e.g. github_pat_11ABC...
	// Listed before the gh*_ prefixes below purely for readability; the two
	// shapes cannot overlap, since "github_pat_" contains no gh?_ prefix.
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]+`),
	// GitHub tokens by prefix: personal access (ghp_), OAuth (gho_), server
	// to server (ghs_), user to server (ghu_) and refresh (ghr_).
	regexp.MustCompile(`gh[posur]_[A-Za-z0-9]+`),
	// Tokens of GitLab, npm, Docker Hub, Slack, Vault, OpenAI and Anthropic. The
	// lengths keep ordinary names that start the same way readable.
	regexp.MustCompile(`\bglpat-[A-Za-z0-9_.-]{20,}`),
	regexp.MustCompile(`\bnpm_[A-Za-z0-9]{30,}`),
	regexp.MustCompile(`\bdckr_[po]at_[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`\bhv[sbr]\.[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\bsk-((proj|svcacct|admin|ant)-[A-Za-z0-9_-]{20,}|[A-Za-z0-9]{32,})`),
	// JSON Web Tokens: two base64 JSON objects, so both start with eyJ.
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]*)?`),
	// AWS access key IDs: long-lived (AKIA) and temporary (ASIA), which is what
	// CI gets when it assumes a role.
	regexp.MustCompile(`A[KS]IA[A-Z0-9]{16}`),
	// Private key blocks. A block cut off before its END line is masked to the
	// end of the text.
	regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|\z)`),
	// Credentials in a URL, e.g. postgres://user:pass@host.
	regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@`),
	// Bearer tokens in Authorization headers. The class covers base64 and
	// base64url alphabets, so a JWT or a padded base64 token is caught whole
	// rather than truncated at its first + or /.
	regexp.MustCompile(`Bearer [A-Za-z0-9._+/=-]+`),
	// Other Authorization headers. Only with the header name, because "basic
	// authentication" is ordinary text.
	regexp.MustCompile(`(?i)authorization"?\s*[:=]\s*"?(basic|token) [^\s"]+`),
	// Command line flags, e.g. --password hunter2. A value of only lowercase
	// letters is kept, or "--password is required" would lose its meaning.
	regexp.MustCompile(`--(?i:` + credentialKey + `)[ \t]+("[^"\n]+"|'[^'\n]+'|([a-z]+[^a-z\s.,:;"'()]|[^a-z\s.,:;"'()<\[-])\S*)`),
	// Assignments to a credential-like key, e.g. password=, AWS_SECRET_ACCESS_KEY=
	// or "clientSecret": in JSON, including JSON embedded in a string. The quoted
	// form is listed first so the unquoted pattern below cannot stop at the first
	// space inside the quotes and leave the rest of the value exposed.
	regexp.MustCompile(`(?i)` + credentialKey + `\\"\s*:\s*\\"[^"]*"`),
	regexp.MustCompile(`(?i)` + credentialKey + `"?\s*[:=]\s*"(\\.|[^"\\])*"`),
	regexp.MustCompile(`(?i)` + credentialKey + `\s*=\s*'[^']*'`),
	regexp.MustCompile(`(?i)` + yamlKey + `'?:\s*'[^']*'`),
	regexp.MustCompile(`(?i)` + credentialKey + `\s*=\s*[^\s"]+`),
	// Unquoted YAML.
	regexp.MustCompile(`(?i)` + yamlKey + `:\s+[^\s"]+`),
}

const redactedPlaceholder = "[REDACTED]"

// Secrets replaces anything in s that looks like a credential.
func Secrets(s string) string {
	for _, re := range redactionPatterns {
		s = re.ReplaceAllString(s, redactedPlaceholder)
	}
	return s
}
