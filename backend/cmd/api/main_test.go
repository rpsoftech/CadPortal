package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
	"github.com/rpsoftech/cad-portal/backend/internal/storage"
)

func TestStorageMode(t *testing.T) {
	tests := []struct {
		explicit, bucket, want string
		wantErr                bool
	}{
		{"", "", "", false},
		{"", "cad-vault", "r2", false},
		{"local", "", "local", false},
		{"local", "cad-vault", "local", false}, // explicit wins over a configured bucket
		{"r2", "", "r2", false},
		{"s3", "", "", true},
		{"LOCAL", "", "", true}, // case matters: reject rather than guess
	}
	for _, tc := range tests {
		got, err := storageMode(tc.explicit, tc.bucket)
		if got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("storageMode(%q,%q) = %q, %v; want %q, err=%v", tc.explicit, tc.bucket, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestListenAddr(t *testing.T) {
	t.Setenv("HTTP_ADDR", "")
	if got := listenAddr(); got != ":8080" {
		t.Errorf("default = %q", got)
	}
	t.Setenv("HTTP_ADDR", "0.0.0.0:9000")
	if got := listenAddr(); got != "0.0.0.0:9000" {
		t.Errorf("configured = %q", got)
	}
}

func TestHealthcheckProbe(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("probed %s, want /healthz", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	addr := ":" + u.Port() // the probe only uses the port, like the container's HTTP_ADDR

	if err := healthcheck(addr); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	status = http.StatusServiceUnavailable
	if err := healthcheck(addr); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("unhealthy server: %v", err)
	}
	srv.Close()
	if err := healthcheck(addr); err == nil {
		t.Error("a stopped server must be unhealthy")
	}
	if err := healthcheck("not-an-address"); err == nil {
		t.Error("a malformed address must be an error")
	}
}

func TestAuditRetentionDays(t *testing.T) {
	tests := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"", 0, false}, {"0", 0, false}, {"90", 90, false}, {"36500", 36500, false},
		{"-1", 0, true}, {"abc", 0, true}, {"1.5", 0, true}, {"36501", 0, true}, {" 30", 0, true},
	}
	for _, tc := range tests {
		got, err := auditRetentionDays(tc.in)
		if got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("auditRetentionDays(%q) = %d, %v; want %d, err=%v", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestCheckR2EnvNamesWhatIsWrong(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	full := map[string]string{
		"S3_ENDPOINT": "https://abc123.r2.cloudflarestorage.com", "S3_BUCKET": "cad-vault",
		"S3_ACCESS_KEY_ID": "id", "S3_SECRET_ACCESS_KEY": "secret",
	}
	if err := checkR2Env(env(full)); err != nil {
		t.Errorf("a complete setup: %v", err)
	}
	// What a copied .env.example looks like: a bucket and a placeholder endpoint, no keys.
	copied := map[string]string{"S3_ENDPOINT": "https://<account_id>.r2.cloudflarestorage.com", "S3_BUCKET": "cad-vault"}
	err := checkR2Env(env(copied))
	if err == nil || !strings.Contains(err.Error(), "S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY are empty") ||
		!strings.Contains(err.Error(), "STORAGE=local") {
		t.Errorf("missing keys: %v", err)
	}
	one := map[string]string{"S3_ENDPOINT": "https://x", "S3_BUCKET": "b", "S3_ACCESS_KEY_ID": "i"}
	if err := checkR2Env(env(one)); err == nil || !strings.Contains(err.Error(), "S3_SECRET_ACCESS_KEY is empty") {
		t.Errorf("one missing: %v", err)
	}
	placeholder := map[string]string{
		"S3_ENDPOINT": "https://<account_id>.r2.cloudflarestorage.com", "S3_BUCKET": "b",
		"S3_ACCESS_KEY_ID": "i", "S3_SECRET_ACCESS_KEY": "s",
	}
	if err := checkR2Env(env(placeholder)); err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Errorf("placeholder endpoint: %v", err)
	}
	if err := checkR2Env(env(map[string]string{"S3_ENDPOINT": "  "})); err == nil {
		t.Error("whitespace counts as empty")
	}
}

func TestIdleTimeoutMinutes(t *testing.T) {
	for in, want := range map[string]int{"": 30, " ": 30, "0": 0, "1": 1, "30": 30, "1440": 1440} {
		if got, err := idleTimeoutMinutes(in); err != nil || got != want {
			t.Errorf("idleTimeoutMinutes(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"-1", "abc", "1.5", "1441", "30m"} {
		if _, err := idleTimeoutMinutes(in); err == nil {
			t.Errorf("idleTimeoutMinutes(%q) accepted", in)
		}
	}
}

func TestEmailList(t *testing.T) {
	got := emailList(" Keyur@Example.com, ,b@x.in ")
	if len(got) != 2 || got[0] != "keyur@example.com" || got[1] != "b@x.in" {
		t.Errorf("emailList = %q", got)
	}
	if emailList("") != nil {
		t.Error("an empty setting names nobody")
	}
}

func TestSessionDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 8 * time.Hour, "1": time.Hour, "12": 12 * time.Hour, "720": 720 * time.Hour} {
		if got, err := sessionDuration(in); err != nil || got != want {
			t.Errorf("sessionDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "-1", "abc", "721", "1.5"} {
		if _, err := sessionDuration(in); err == nil {
			t.Errorf("sessionDuration(%q) accepted", in)
		}
	}
}

func TestSessionMaxDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 7 * 24 * time.Hour, " 14 ": 14 * time.Hour, "2160": 2160 * time.Hour} {
		if got, err := sessionMaxDuration(in); err != nil || got != want {
			t.Errorf("sessionMaxDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "-3", "x", "2161", "2.5"} {
		if _, err := sessionMaxDuration(in); err == nil {
			t.Errorf("sessionMaxDuration(%q) accepted", in)
		}
	}
}

func TestFileRetention(t *testing.T) {
	for in, want := range map[string]time.Duration{"": service.DefaultRetention, "0": 0, "7": 7 * 24 * time.Hour, "3650": 3650 * 24 * time.Hour} {
		if got, err := fileRetention(in); err != nil || got != want {
			t.Errorf("fileRetention(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"-1", "abc", "1.5", "3651", " "} {
		if _, err := fileRetention(in); err == nil {
			t.Errorf("fileRetention(%q) accepted", in)
		}
	}
}

func TestBackupMaxAge(t *testing.T) {
	cases := []struct {
		v, storage, bucket string
		want               time.Duration
	}{
		{"", "", "cad-vault", 36 * time.Hour}, // R2 is configured: a real installation
		{"", "r2", "", 36 * time.Hour},
		{"", "local", "", 0}, // development has no backup service
		{"", "", "", 0},
		{"48", "", "cad-vault", 48 * time.Hour},
		{"0", "", "cad-vault", 0}, // switched off
		{"12", "local", "", 12 * time.Hour},
	}
	for _, c := range cases {
		if got, err := backupMaxAge(c.v, c.storage, c.bucket); err != nil || got != c.want {
			t.Errorf("backupMaxAge(%q,%q,%q) = %v, %v; want %v", c.v, c.storage, c.bucket, got, err, c.want)
		}
	}
	for _, bad := range []string{"-1", "x", "1.5", "9000"} {
		if _, err := backupMaxAge(bad, "", ""); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestBackupBucketView(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if b, err := backupBucket(env(nil)); b != nil || err != nil {
		t.Errorf("nothing set must mean not configured, got %v %v", b, err)
	}
	full := map[string]string{
		"S3_ENDPOINT": "https://acct.r2.cloudflarestorage.com", "BACKUP_S3_BUCKET": "bk",
		"BACKUP_VIEW_ACCESS_KEY_ID": "view", "BACKUP_VIEW_SECRET_ACCESS_KEY": "s",
	}
	if b, err := backupBucket(env(full)); b == nil || err != nil {
		t.Errorf("complete setup (endpoint inherited from S3_ENDPOINT): %v %v", b, err)
	}
	// Half a setup is an error that names what is missing, not a silently dead screen.
	half := map[string]string{"BACKUP_S3_BUCKET": "bk"}
	if _, err := backupBucket(env(half)); err == nil || !strings.Contains(err.Error(), "BACKUP_VIEW_ACCESS_KEY_ID") {
		t.Errorf("half configured: %v", err)
	}
	noEndpoint := map[string]string{"BACKUP_S3_BUCKET": "bk", "BACKUP_VIEW_ACCESS_KEY_ID": "v", "BACKUP_VIEW_SECRET_ACCESS_KEY": "s"}
	if _, err := backupBucket(env(noEndpoint)); err == nil || !strings.Contains(err.Error(), "BACKUP_S3_ENDPOINT") {
		t.Errorf("no endpoint: %v", err)
	}
	// The portal must not be handed the token that can write backups.
	same := map[string]string{
		"BACKUP_S3_ENDPOINT": "https://x", "BACKUP_S3_BUCKET": "bk", "BACKUP_S3_ACCESS_KEY_ID": "write",
		"BACKUP_VIEW_ACCESS_KEY_ID": "write", "BACKUP_VIEW_SECRET_ACCESS_KEY": "s",
	}
	if _, err := backupBucket(env(same)); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("write token as view token: %v", err)
	}
}

func TestMailConfig(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if s, base, err := mailConfig(env(nil)); s != nil || base != "" || err != nil {
		t.Errorf("nothing set means no email: %v %q %v", s, base, err)
	}
	ok := map[string]string{"SMTP_HOST": "smtp.example.com", "SMTP_FROM": "CadPortal <portal@example.com>", "APP_BASE_URL": "https://cad.example.com/"}
	s, base, err := mailConfig(env(ok))
	if s == nil || err != nil || base != "https://cad.example.com" {
		t.Errorf("complete setup: %v %q %v", s, base, err)
	}
	cases := map[string]map[string]string{
		"APP_BASE_URL": {"SMTP_HOST": "h", "SMTP_FROM": "p@example.com"},
		"SMTP_FROM":    {"SMTP_HOST": "h", "APP_BASE_URL": "https://x.example.com"},
		"SMTP_PORT":    {"SMTP_HOST": "h", "SMTP_FROM": "p@example.com", "APP_BASE_URL": "https://x.example.com", "SMTP_PORT": "abc"},
		"SMTP_TLS":     {"SMTP_HOST": "h", "SMTP_FROM": "p@example.com", "APP_BASE_URL": "https://x.example.com", "SMTP_TLS": "ssl"},
		"together":     {"SMTP_HOST": "h", "SMTP_FROM": "p@example.com", "APP_BASE_URL": "https://x.example.com", "SMTP_USERNAME": "u"},
	}
	for want, m := range cases {
		if _, _, err := mailConfig(env(m)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	// A path in the base address would produce broken links.
	bad := map[string]string{"SMTP_HOST": "h", "SMTP_FROM": "p@example.com", "APP_BASE_URL": "https://x.example.com/portal"}
	if _, _, err := mailConfig(env(bad)); err == nil {
		t.Error("APP_BASE_URL with a path accepted")
	}
}

func TestStartHeartbeatChecksItsSettings(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Off by default: the returned channel is already closed.
	done, err := startHeartbeat(ctx, nil, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	default:
		t.Error("with no HEARTBEAT_URL there is nothing to wait for")
	}
	if _, err := startHeartbeat(ctx, nil, env(map[string]string{"HEARTBEAT_URL": "hc-ping.com/abc"})); err == nil || !strings.Contains(err.Error(), "HEARTBEAT_URL") {
		t.Errorf("a URL without a scheme: %v", err)
	}
	for _, bad := range []string{"0", "-5", "x", "2000"} {
		_, err := startHeartbeat(ctx, nil, env(map[string]string{"HEARTBEAT_URL": "https://hc-ping.com/abc", "HEARTBEAT_INTERVAL_MINUTES": bad}))
		if err == nil || !strings.Contains(err.Error(), "HEARTBEAT_INTERVAL_MINUTES") {
			t.Errorf("interval %q accepted: %v", bad, err)
		}
	}
}

func TestAppBaseURL(t *testing.T) {
	env := func(v string) func(string) string { return func(string) string { return v } }
	for in, want := range map[string]string{"": "", "  ": "", "https://cad.example.com/": "https://cad.example.com", "http://localhost:4200": "http://localhost:4200"} {
		if got, err := appBaseURL(env(in)); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"cad.example.com", "ftp://cad.example.com", "https://cad.example.com/portal", "https://cad.example.com/?x=1", "https://"} {
		if _, err := appBaseURL(env(in)); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestStorageKeyPrefix(t *testing.T) {
	t.Setenv("STORAGE", "local")
	t.Setenv("S3_BUCKET", "")
	t.Setenv("LOCAL_STORAGE_DIR", t.TempDir())
	t.Setenv("S3_KEY_PREFIX", "test")
	svc := &service.Service{}
	if _, err := configureStorage(svc, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	p, ok := svc.Store.(*storage.Prefixed)
	if !ok || p.Prefix != "test/" {
		t.Fatalf("store = %T %+v", svc.Store, svc.Store)
	}
	t.Setenv("S3_KEY_PREFIX", "../x")
	if _, err := configureStorage(&service.Service{}, "0123456789abcdef0123456789abcdef"); err == nil {
		t.Error("a bad prefix must stop the server")
	}
	t.Setenv("S3_KEY_PREFIX", "")
	svc = &service.Service{}
	if _, err := configureStorage(svc, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.Store.(*storage.Prefixed); ok {
		t.Error("no prefix keeps the store as it was")
	}
}

// The visitor's address reaches the API through Caddy and the web container, each adding to
// X-Forwarded-For. Only private-network hops are trusted, so the right-most address that is not a
// proxy is the visitor's, and an address a visitor writes into the header themselves is ignored.
func TestClientAddressThroughProxies(t *testing.T) {
	proxies, err := trustedProxies("")
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if err := r.SetTrustedProxies(proxies); err != nil {
		t.Fatal(err)
	}
	r.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
	ip := func(remote, xff string) string {
		req := httptest.NewRequest(http.MethodGet, "/ip", nil)
		req.RemoteAddr = remote
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Body.String()
	}
	cases := []struct{ name, remote, xff, want string }{
		// Caddy (host, 172.18.0.1 to the containers) then the web container (172.18.0.5).
		{"two hops", "172.18.0.5:41000", "49.36.10.20, 172.18.0.1", "49.36.10.20"},
		{"one hop", "172.18.0.5:41000", "49.36.10.20", "49.36.10.20"},
		{"spoofed header", "172.18.0.5:41000", "1.2.3.4, 49.36.10.20, 172.18.0.1", "49.36.10.20"},
		{"straight from the internet", "49.36.10.20:5000", "1.2.3.4", "49.36.10.20"},
		{"no header", "172.18.0.5:41000", "", "172.18.0.5"},
	}
	for _, tc := range cases {
		if got := ip(tc.remote, tc.xff); got != tc.want {
			t.Errorf("%s: client address %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTrustedProxiesSetting(t *testing.T) {
	if p, err := trustedProxies("none"); err != nil || p != nil {
		t.Errorf("none = %v %v", p, err)
	}
	if p, err := trustedProxies(" 10.1.2.3, 203.0.113.0/24 "); err != nil || len(p) != 2 || p[1] != "203.0.113.0/24" {
		t.Errorf("list = %v %v", p, err)
	}
	if _, err := trustedProxies("caddy"); err == nil {
		t.Error("a name instead of an address should be refused")
	}
}
