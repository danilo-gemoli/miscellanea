package kubeconfig

import (
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func TestTokenContextPathsAndTransport(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0600); err != nil {
		t.Fatal(err)
	}
	config := clientcmdapi.NewConfig()
	config.Clusters["cluster"] = &clientcmdapi.Cluster{Server: "https://api.example.test:6443", CertificateAuthority: "ca.crt", TLSServerName: "api.example.test"}
	config.Contexts["context"] = &clientcmdapi.Context{Cluster: "cluster", AuthInfo: "user"}
	config.AuthInfos["user"] = &clientcmdapi.AuthInfo{
		TokenFile: "tokens/user.token", Token: "must-not-be-used",
		Exec: &clientcmdapi.ExecConfig{Command: "must-not-run", APIVersion: "client.authentication.k8s.io/v1", InteractiveMode: clientcmdapi.NeverExecInteractiveMode},
	}
	if err := clientcmd.WriteToFile(*config, filepath.Join(dir, "config.yaml")); err != nil {
		t.Fatal(err)
	}
	contexts, err := loadTokenContexts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(contexts) != 1 || contexts[0].tokenFile != filepath.Join(dir, "tokens", "user.token") {
		t.Fatalf("unexpected contexts: %#v", contexts)
	}
	restConfig := contexts[0].config
	if restConfig.CAFile != filepath.Join(dir, "ca.crt") || restConfig.ServerName != "api.example.test" {
		t.Fatal("cluster TLS settings were not preserved")
	}
	if restConfig.BearerToken != "" || restConfig.BearerTokenFile != "" || restConfig.ExecProvider != nil {
		t.Fatal("unrelated credentials could affect token validation")
	}
}

func TestValidToken(t *testing.T) {
	for _, tt := range []struct {
		name   string
		token  string
		status int
		body   string
		valid  bool
		err    string
	}{
		{"missing", "", 0, "", false, ""},
		{"empty", " \n", 0, "", false, ""},
		{"authenticated", "valid-secret\n", 200, `{"metadata":{"name":"user"}}`, true, ""},
		{"expired", "expired-secret", 401, "", false, ""},
		{"anonymous", "secret", 200, `{"metadata":{"name":"system:anonymous"}}`, false, ""},
		{"forbidden", "secret", 403, "", false, "HTTP status 403"},
		{"unavailable", "secret", 503, "", false, "HTTP status 503"},
		{"redirect", "secret", 302, "", false, "HTTP status 302"},
		{"malformed", "secret", 200, "not JSON", false, "read current user"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Path != "/apis/user.openshift.io/v1/users/~" || r.Header.Get("Authorization") != "Bearer "+strings.TrimSpace(tt.token) {
					t.Error("incorrect user API request")
				}
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "user.token")
			if tt.token != "" {
				if err := os.WriteFile(path, []byte(tt.token), 0600); err != nil {
					t.Fatal(err)
				}
			}
			// Verification must use the cluster CA, without disabling TLS checks.
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			entry := tokenContext{tokenFile: path, config: &rest.Config{Host: server.URL, TLSClientConfig: rest.TLSClientConfig{CAData: ca}}}
			valid, err := entry.validToken(t.Context())
			if valid != tt.valid || tt.err == "" && err != nil || tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)) {
				t.Fatalf("validToken = %t, %v; want %t, %q", valid, err, tt.valid, tt.err)
			}
			if got := requests.Load(); tt.status == 0 && got != 0 || tt.status != 0 && got != 1 {
				t.Fatalf("unexpected API request count: %d", got)
			}
		})
	}
}
