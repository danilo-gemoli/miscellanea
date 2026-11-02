package kubeconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestGenerateLogsEventsWithoutCredentials(t *testing.T) {
	core, events := observer.New(zap.InfoLevel)
	logger := zap.New(core)
	dir := t.TempDir()
	input := "alice,https://api.example.com,app.ci,ci"
	if err := Generate(strings.NewReader(input), dir, logger); err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, event := range events.All() {
		messages = append(messages, event.Message)
	}
	want := []string{"generating kubeconfigs", "kubeconfig written", "kubeconfig generation completed"}
	if !reflect.DeepEqual(messages, want) {
		t.Fatalf("events = %v, want %v", messages, want)
	}
	if got := events.All()[0].ContextMap()["contexts"]; got != int64(1) {
		t.Fatalf("logged context count = %v, want 1", got)
	}
	const secret = "sha256~do-not-log-this-token"
	if err := os.WriteFile(filepath.Join(dir, "app.ci.token"), []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Generate(strings.NewReader(input), dir, logger); err != nil {
		t.Fatal(err)
	}
	if got := events.Len(); got != 2*len(want) {
		t.Fatalf("expected only config generation events, got %d events", got)
	}
	for _, event := range events.All() {
		for _, field := range event.ContextMap() {
			if value, ok := field.(string); ok && strings.Contains(value, secret) {
				t.Fatal("log contains a credential")
			}
		}
	}
}
