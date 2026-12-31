package docker

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// googleLogin answers like the token endpoint and like the metadata server that
// every machine on Google Cloud can reach.
func googleLogin(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Metadata-Flavor", "Google")
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"from-file","token_type":"Bearer","expires_in":3600}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/token") {
			_, _ = w.Write([]byte(`{"access_token":"from-metadata","token_type":"Bearer","expires_in":3600}`))
			return
		}
		_, _ = w.Write([]byte("project"))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestGoogleLogin(t *testing.T) {
	server := googleLogin(t)
	t.Setenv("HOME", t.TempDir()) // no gcloud login
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("GCE_METADATA_HOST", strings.TrimPrefix(server.URL, "http://"))
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	a := NewAuthProvider()

	if _, err := a.getServiceAccountAuth("gcr.io"); err == nil {
		t.Error("a missing GOOGLE_APPLICATION_CREDENTIALS was not reported")
	}
	got, err := a.getDefaultCredentialsAuth("gcr.io")
	if err != nil || got.Password != "from-metadata" || got.ServerAddress != "gcr.io" {
		t.Errorf("on Google Cloud: %q, %v", got.Password, err)
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "a@example.com", "token_uri": server.URL + "/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "key.json")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path)
	if got, err = a.getServiceAccountAuth("gcr.io"); err != nil || got.Password != "from-file" {
		t.Errorf("with a key file: %q, %v", got.Password, err)
	}
	if err := a.verifyServiceAccount(t.Context()); err != nil {
		t.Error(err)
	}
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path+".missing")
	if _, err = a.getServiceAccountAuth("gcr.io"); err == nil {
		t.Error("a missing key file was ignored")
	}
}
