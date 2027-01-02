package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // exhibition days and slips are counted in India time; the image may have no zone data

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rpsoftech/cad-portal/backend/chatbot"
	"github.com/rpsoftech/cad-portal/backend/internal/alert"
	"github.com/rpsoftech/cad-portal/backend/internal/backup"
	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/handlers"
	"github.com/rpsoftech/cad-portal/backend/internal/heartbeat"
	"github.com/rpsoftech/cad-portal/backend/internal/logx"
	"github.com/rpsoftech/cad-portal/backend/internal/mailer"
	"github.com/rpsoftech/cad-portal/backend/internal/migrate"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
	"github.com/rpsoftech/cad-portal/backend/internal/storage"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

// shutdownGrace is how long in-flight requests (uploads included) may finish after SIGTERM.
const shutdownGrace = 30 * time.Second

func main() {
	// `api healthcheck` probes the running server; the container image has no curl.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(listenAddr()); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func listenAddr() string {
	if a := os.Getenv("HTTP_ADDR"); a != "" {
		return a
	}
	return ":8080"
}

func healthcheck(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

func run() error {
	logger, err := logx.New(os.Stderr, os.Getenv("LOG_FORMAT"), os.Getenv("LOG_LEVEL"))
	if err != nil {
		return err
	}
	logx.Setup(logger)

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	jwtSecret := os.Getenv("JWT_SECRET")
	if len(jwtSecret) < 32 {
		return errors.New("JWT_SECRET is required and must be at least 32 characters")
	}

	// SIGTERM is what `docker stop` and Kubernetes send.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if os.Getenv("AUTO_MIGRATE") == "true" {
		if err := migrate.Up(dbURL); err != nil {
			return err
		}
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	svc := service.New(pool)
	localStore, err := configureStorage(svc, jwtSecret)
	if err != nil {
		return err
	}
	if localStore != nil {
		defer localStore.Close()
	}

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		service.RunRecalcWorker(ctx, pool, func(err error) { log.Printf("recalc worker: %v", err) })
	}()

	retentionDays, err := auditRetentionDays(os.Getenv("AUDIT_RETENTION_DAYS"))
	if err != nil {
		return err
	}
	svc.Retention, err = fileRetention(os.Getenv("DELETED_FILE_RETENTION_DAYS"))
	if err != nil {
		return err
	}
	svc.BackupMaxAge, err = backupMaxAge(os.Getenv("BACKUP_MAX_AGE_HOURS"), os.Getenv("STORAGE"), os.Getenv("S3_BUCKET"))
	if err != nil {
		return err
	}
	svc.CADZipMaxFiles, svc.CADZipMaxBytes, err = cadZipCaps(os.Getenv("CAD_ZIP_MAX_FILES"), os.Getenv("CAD_ZIP_MAX_MB"))
	if err != nil {
		return err
	}
	idleMinutes, err := idleTimeoutMinutes(os.Getenv("IDLE_TIMEOUT_MINUTES"))
	if err != nil {
		return err
	}
	// The server ends a login that has been idle a little longer than the web app's own timeout (see
	// service.SessionIdleGrace), so a stolen or forgotten token stops working, not only the browser tab.
	svc.SessionIdle = service.SessionIdleLimit(idleMinutes)
	sessionTTL, err := sessionDuration(os.Getenv("SESSION_HOURS"))
	if err != nil {
		return err
	}
	sessionMax, err := sessionMaxDuration(os.Getenv("SESSION_MAX_HOURS"))
	if err != nil {
		return err
	}
	sender, baseURL, err := mailConfig(os.Getenv)
	if err != nil {
		return err
	}
	if svc.AppBaseURL, err = appBaseURL(os.Getenv); err != nil {
		return err
	}
	if sender != nil {
		svc.Mail, svc.AppBaseURL = sender, baseURL
		log.Printf("password reset by email is on (SMTP host %s)", os.Getenv("SMTP_HOST"))
	}
	svc.SettingsKey = []byte(jwtSecret) // encrypts secrets kept on the Settings screen
	// The WhatsApp chat bot module, with the portal as its host. Its secrets are kept with a key made from
	// the same secret, and it does nothing until a webhook secret is set on its screen.
	// It has a few database connections of its own, so a busy chat bot cannot take those of the rest of
	// the portal. None is held while a flow waits on an outside API.
	botCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return err
	}
	botCfg.MaxConns = 10
	botPool, err := pgxpool.NewWithConfig(ctx, botCfg)
	if err != nil {
		return err
	}
	defer botPool.Close()
	svc.Bot = &chatbot.Engine{Pool: botPool, Host: service.BotHost{S: svc}, Key: []byte(jwtSecret)}
	// Exhibition order messages go through the owner's WhatsApp HTTP API 2 server; unset means off
	// unless an admin sets it on the Settings screen.
	if wa := whatsapp.New(os.Getenv("WHATSAPP_API_URL"), os.Getenv("WHATSAPP_API_TOKEN")); wa != nil {
		svc.WhatsApp = wa
		log.Printf("WhatsApp sending is on (%s)", wa.BaseURL)
	}
	if tz := strings.TrimSpace(os.Getenv("EXHIBITION_TZ")); tz != "" {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return fmt.Errorf("EXHIBITION_TZ: %w", err)
		}
		svc.ExhibitionTZ = loc
	}
	bucket, err := backupBucket(os.Getenv)
	if err != nil {
		return err
	}
	if bucket != nil {
		svc.BackupBucket = bucket
	}
	heartbeatDone, err := startHeartbeat(ctx, pool, os.Getenv)
	if err != nil {
		return err
	}
	// Messages to a phone (Telegram, a webhook) when the database stops answering or the API starts returning
	// server errors. Nothing configured means off.
	notifier, err := alert.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	alertDone := make(chan struct{})
	if notifier.Enabled() {
		slog.Info("alerts on", "channels", notifier.Channels(), "server", notifier.Server, "min_level", notifier.Min.String())
		go func() {
			defer close(alertDone)
			alert.WatchDatabase(ctx, notifier, time.Minute, pool.Ping)
		}()
	} else {
		close(alertDone)
	}
	purgeDone := make(chan struct{})
	go func() {
		defer close(purgeDone)
		service.RunTrashPurge(ctx, svc)
	}()
	pruneDone := make(chan struct{})
	go func() {
		defer close(pruneDone)
		runAuditRetention(ctx, svc, retentionDays)
	}()
	// Welcome messages, contact cards and design lists go out one at a time, with the pause set on
	// the Settings screen between them. Unsent messages wait in the database across restarts.
	queueDone := make(chan struct{})
	go func() {
		defer close(queueDone)
		svc.RunSendQueue(ctx, func(f string, a ...any) { slog.Warn(fmt.Sprintf(f, a...)) })
	}()

	// Release mode comes from GIN_MODE=release. The web container (and any proxy on the host) sits on
	// a private network address and forwards the visitor's own address; trusting those lets the
	// public form's per-address limits see each visitor, not the proxy. A forwarded address is only
	// read from a trusted proxy, so a visitor cannot spoof it from outside.
	r := gin.New()
	proxies, err := trustedProxies(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		return err
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		return fmt.Errorf("TRUSTED_PROXIES: %w", err)
	}
	// The error watch sits outside the recovery, so it also sees the 500 that a panic turns into.
	r.Use(logx.Middleware(logger), (&alert.ErrorWatch{N: notifier}).Middleware(), logx.Recovery(logger))
	(&handlers.H{
		S: svc, JWTSecret: []byte(jwtSecret), Validate: svc.ValidateToken, Session: svc.CheckSession, LocalFiles: localStore,
		TokenTTL: sessionTTL, SessionMax: sessionMax, IdleTimeoutMinutes: idleMinutes, MobileEditors: emailList(os.Getenv("CUSTOMER_MOBILE_EDITORS")),
	}).Register(r)

	srv := &http.Server{
		Addr:              listenAddr(),
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No Read/WriteTimeout: CAD uploads and downloads stream large bodies.
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	log.Printf("listening on %s", srv.Addr)

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	log.Print("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	err = srv.Shutdown(shutCtx)
	svc.WaitMail()
	<-workerDone
	<-heartbeatDone
	<-alertDone
	<-pruneDone
	<-queueDone
	<-purgeDone
	return err
}

// configureStorage selects the object store: an explicit STORAGE wins; otherwise R2
// when a bucket is configured; otherwise uploads are disabled.
func configureStorage(svc *service.Service, jwtSecret string) (*storage.Local, error) {
	// S3_KEY_PREFIX keeps this installation's files in one folder of a bucket another installation also
	// uses (a test copy beside staging). Empty, the default, stores at the top of the bucket as before.
	prefix, err := storage.CleanPrefix(os.Getenv("S3_KEY_PREFIX"))
	if err != nil {
		return nil, err
	}
	defer func() {
		if prefix != "" && svc.Store != nil {
			svc.Store = storage.WithPrefix(svc.Store, prefix)
			log.Printf("Files are stored under %s in the bucket (S3_KEY_PREFIX)", prefix)
		}
	}()
	switch mode, err := storageMode(os.Getenv("STORAGE"), os.Getenv("S3_BUCKET")); {
	case err != nil:
		return nil, err
	case mode == "r2":
		if err := checkR2Env(os.Getenv); err != nil {
			return nil, err
		}
		store, err := storage.NewR2(storage.Config{
			Endpoint: os.Getenv("S3_ENDPOINT"), Region: os.Getenv("S3_REGION"),
			Bucket:      os.Getenv("S3_BUCKET"),
			AccessKeyID: os.Getenv("S3_ACCESS_KEY_ID"), SecretAccessKey: os.Getenv("S3_SECRET_ACCESS_KEY"),
		})
		if err != nil {
			return nil, err
		}
		svc.Store = store
	case mode == "local":
		dir := os.Getenv("LOCAL_STORAGE_DIR")
		if dir == "" {
			dir = "data/uploads"
		}
		local, err := storage.NewLocal(dir, []byte(jwtSecret))
		if err != nil {
			return nil, err
		}
		svc.Store = local
		log.Printf("WARNING: CAD files are stored on local disk (%s). This is for development only; use R2 in production.", dir)
		return local, nil
	default:
		log.Print("No storage configured (set S3_BUCKET for R2, or STORAGE=local for development): CAD upload/download disabled")
	}
	return nil, nil
}

func storageMode(explicit, bucket string) (string, error) {
	switch explicit {
	case "local", "r2":
		return explicit, nil
	case "":
		if bucket != "" {
			return "r2", nil
		}
		return "", nil
	default:
		return "", fmt.Errorf("STORAGE must be %q or %q, got %q", "local", "r2", explicit)
	}
}

// auditRetentionDays parses AUDIT_RETENTION_DAYS. Empty or 0 keeps the log forever.
func auditRetentionDays(v string) (int, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 36500 {
		return 0, fmt.Errorf("AUDIT_RETENTION_DAYS must be a whole number of days (0 keeps everything), got %q", v)
	}
	return n, nil
}

// runAuditRetention deletes audit entries older than the retention window, once at start
// and then hourly, until ctx is cancelled. With days == 0 it does nothing.
func runAuditRetention(ctx context.Context, svc *service.Service, days int) {
	if days == 0 {
		return
	}
	prune := func() {
		cutoff := time.Now().AddDate(0, 0, -days)
		if n, err := svc.PruneAudit(ctx, cutoff); err != nil {
			log.Printf("audit retention: %v", err)
		} else if n > 0 {
			log.Printf("audit retention: removed %d entries older than %d days", n, days)
		}
	}
	prune()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			prune()
		}
	}
}

// checkR2Env says exactly what is wrong with an incomplete or placeholder R2 setup, instead of a
// generic "required" that leaves the API restarting in a loop with nobody knowing which of the
// four values to fix.
func checkR2Env(getenv func(string) string) error {
	var missing []string
	for _, name := range []string{"S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"} {
		if strings.TrimSpace(getenv(name)) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("R2 storage is selected (S3_BUCKET is set) but %s %s empty: fill them in, or clear S3_BUCKET to run without file storage, or set STORAGE=local to try it out on local disk",
			strings.Join(missing, ", "), map[bool]string{true: "is", false: "are"}[len(missing) == 1])
	}
	if strings.ContainsAny(getenv("S3_ENDPOINT"), "<>") {
		return fmt.Errorf("S3_ENDPOINT still holds the placeholder from .env.example (%q): put your Cloudflare account id in it", getenv("S3_ENDPOINT"))
	}
	return nil
}

// appBaseURL reads APP_BASE_URL, the public address of the portal (no path, no trailing slash). It is
// empty when unset. Emailed reset links and the QR codes on job bags are built from it.
func appBaseURL(getenv func(string) string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(getenv("APP_BASE_URL")), "/")
	if base == "" {
		return "", nil
	}
	if u, err := url.Parse(base); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("APP_BASE_URL must be the public address of the portal, like https://cad.example.com")
	}
	return base, nil
}

// mailConfig reads the SMTP settings that make "forgot password" send emails. With SMTP_HOST empty
// nothing is configured and people are told to ask an admin for a reset link. APP_BASE_URL is the public
// address the emailed link points to, so it is required whenever mail is on.
func mailConfig(getenv func(string) string) (mailer.Sender, string, error) {
	val := func(n string) string { return strings.TrimSpace(getenv(n)) }
	if val("SMTP_HOST") == "" {
		return nil, "", nil
	}
	base, err := appBaseURL(getenv)
	if err != nil || base == "" {
		return nil, "", errors.New("APP_BASE_URL must be the public address of the portal, like https://cad.example.com, when SMTP_HOST is set")
	}
	port := 587
	if v := val("SMTP_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, "", fmt.Errorf("SMTP_PORT must be a number, got %q", v)
		}
		port = n
	}
	mode := mailer.TLSMode(strings.ToLower(val("SMTP_TLS")))
	if mode == "" {
		mode = mailer.STARTTLS
		if port == 465 {
			mode = mailer.Implicit
		}
	}
	m, err := mailer.New(mailer.Config{
		Host: val("SMTP_HOST"), Port: port, Username: val("SMTP_USERNAME"), Password: getenv("SMTP_PASSWORD"),
		From: val("SMTP_FROM"), TLS: mode,
	})
	if err != nil {
		return nil, "", err
	}
	return m, base, nil
}

// startHeartbeat pings HEARTBEAT_URL every HEARTBEAT_INTERVAL_MINUTES (default 5) while the API can reach
// its database, so an outside monitor notices when the portal goes quiet. Not set means no heartbeat. The
// returned channel closes when it has stopped.
func startHeartbeat(ctx context.Context, pool *pgxpool.Pool, getenv func(string) string) (<-chan struct{}, error) {
	done := make(chan struct{})
	url := strings.TrimSpace(getenv("HEARTBEAT_URL"))
	if url == "" {
		close(done)
		return done, nil
	}
	if err := heartbeat.Validate(url); err != nil {
		return nil, fmt.Errorf("HEARTBEAT_URL: %w", err)
	}
	mins := 5
	if v := strings.TrimSpace(getenv("HEARTBEAT_INTERVAL_MINUTES")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1440 {
			return nil, fmt.Errorf("HEARTBEAT_INTERVAL_MINUTES must be 1 to 1440, got %q", v)
		}
		mins = n
	}
	slog.Info("heartbeat on", "host", heartbeat.Host(url), "every_minutes", mins)
	go func() {
		defer close(done)
		interval := time.Duration(mins) * time.Minute
		// With several API instances only one pings per interval: each tick it claims the slot in the
		// database (an atomic upsert), and the others skip. If the pinging instance stops, another takes
		// over within one interval.
		gate := func(ctx context.Context) (bool, error) {
			n, err := db.New(pool).ClaimMaintenanceSlot(ctx, db.ClaimMaintenanceSlotParams{
				Name: "heartbeat", MinGapSeconds: (interval * 9 / 10).Seconds()})
			return n == 1, err
		}
		heartbeat.RunGated(ctx, url, interval, pool.Ping, gate,
			func(format string, a ...any) { slog.Warn(fmt.Sprintf(format, a...)) })
	}()
	return done, nil
}

// backupBucket gives the portal a read-only view of the backup bucket, so the Backups screen can list
// and offer the stored dumps. It uses its own token (BACKUP_VIEW_*), never the one the backup service
// writes with. Nothing set means the screen shows run history only; a half-filled setup is an error.
func backupBucket(getenv func(string) string) (*backup.S3, error) {
	val := func(n string) string { return strings.TrimSpace(getenv(n)) }
	required := []string{"BACKUP_S3_BUCKET", "BACKUP_VIEW_ACCESS_KEY_ID", "BACKUP_VIEW_SECRET_ACCESS_KEY"}
	var missing []string
	for _, n := range required {
		if val(n) == "" {
			missing = append(missing, n)
		}
	}
	if len(missing) == len(required) {
		return nil, nil // not configured: the screen shows run history only
	}
	endpoint := val("BACKUP_S3_ENDPOINT")
	if endpoint == "" {
		endpoint = val("S3_ENDPOINT")
	}
	if endpoint == "" {
		missing = append(missing, "BACKUP_S3_ENDPOINT")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("the backup bucket view is half configured: %s empty (set all of them, or none)", strings.Join(missing, ", "))
	}
	if w := val("BACKUP_S3_ACCESS_KEY_ID"); w != "" && w == val("BACKUP_VIEW_ACCESS_KEY_ID") {
		return nil, errors.New("BACKUP_VIEW_ACCESS_KEY_ID is the backup service's write token: give the portal a separate read-only token")
	}
	return backup.NewS3(backup.S3Config{
		Endpoint: endpoint, Region: val("BACKUP_S3_REGION"), Bucket: val("BACKUP_S3_BUCKET"),
		AccessKeyID: val("BACKUP_VIEW_ACCESS_KEY_ID"), SecretAccessKey: val("BACKUP_VIEW_SECRET_ACCESS_KEY"),
	})
}

// backupMaxAge parses BACKUP_MAX_AGE_HOURS: how old the last good backup may be before the setup
// checklist warns. Empty means 36 hours when files live in R2 (a real installation) and no check
// otherwise (local development has no backup service); 0 turns the check off.
func backupMaxAge(v, storageEnv, bucket string) (time.Duration, error) {
	if v == "" {
		if mode, err := storageMode(storageEnv, bucket); err == nil && mode == "r2" {
			return 36 * time.Hour, nil
		}
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 8760 {
		return 0, fmt.Errorf("BACKUP_MAX_AGE_HOURS must be a whole number of hours (0 turns the warning off), got %q", v)
	}
	return time.Duration(n) * time.Hour, nil
}

// idleTimeoutMinutes parses IDLE_TIMEOUT_MINUTES: how long the web app may sit without activity before it
// signs the user out, and (with a short grace) how long the server keeps a login that makes no requests.
// Empty means 30, and 0 turns both off.
func idleTimeoutMinutes(v string) (int, error) {
	if strings.TrimSpace(v) == "" {
		return 30, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 || n > 1440 {
		return 0, fmt.Errorf("IDLE_TIMEOUT_MINUTES must be a whole number of minutes from 0 (off) to 1440, got %q", v)
	}
	return n, nil
}

// emailList parses a comma-separated list of sign-in emails (CUSTOMER_MOBILE_EDITORS), lower-cased, blanks
// left out.
func emailList(v string) []string {
	var out []string
	for _, e := range strings.Split(v, ",") {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// sessionDuration parses SESSION_HOURS: how long a login token lasts. While the user is active the web app
// renews it before it runs out, up to SESSION_MAX_HOURS after sign-in.
// Empty means handlers.DefaultTokenTTL (8 hours).
func sessionDuration(v string) (time.Duration, error) {
	if strings.TrimSpace(v) == "" {
		return handlers.DefaultTokenTTL, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 || n > 720 {
		return 0, fmt.Errorf("SESSION_HOURS must be a whole number of hours from 1 to 720, got %q", v)
	}
	return time.Duration(n) * time.Hour, nil
}

// sessionMaxDuration parses SESSION_MAX_HOURS: how long a login in use can be kept going by renewing its
// token, counted from sign-in. Empty means handlers.DefaultSessionMax (7 days); a value at or below
// SESSION_HOURS turns renewing off, so a login ends SESSION_HOURS after sign-in as before.
func sessionMaxDuration(v string) (time.Duration, error) {
	if strings.TrimSpace(v) == "" {
		return handlers.DefaultSessionMax, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 || n > 2160 {
		return 0, fmt.Errorf("SESSION_MAX_HOURS must be a whole number of hours from 1 to 2160, got %q", v)
	}
	return time.Duration(n) * time.Hour, nil
}

// fileRetention parses DELETED_FILE_RETENTION_DAYS: how long a removed or replaced CAD file, photo or
// video is kept (and can be restored) before it is deleted for good. Empty means 30 days, and 0
// deletes at once.
func fileRetention(v string) (time.Duration, error) {
	if v == "" {
		return service.DefaultRetention, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 3650 {
		return 0, fmt.Errorf("DELETED_FILE_RETENTION_DAYS must be a whole number of days (0 deletes at once), got %q", v)
	}
	return time.Duration(n) * 24 * time.Hour, nil
}

// cadZipCaps reads the limits of one CAD ZIP download: CAD_ZIP_MAX_FILES (default 1000) and
// CAD_ZIP_MAX_MB (default 5120, that is 5 GiB, counted in original file bytes).
func cadZipCaps(files, mb string) (int, int64, error) {
	maxFiles, maxBytes := service.DefaultCADZipMaxFiles, service.DefaultCADZipMaxBytes
	if files != "" {
		n, err := strconv.Atoi(files)
		if err != nil || n < 1 || n > 100000 {
			return 0, 0, fmt.Errorf("CAD_ZIP_MAX_FILES must be a whole number from 1 to 100000, got %q", files)
		}
		maxFiles = n
	}
	if mb != "" {
		n, err := strconv.Atoi(mb)
		if err != nil || n < 1 || n > 1<<20 {
			return 0, 0, fmt.Errorf("CAD_ZIP_MAX_MB must be a whole number of megabytes (1 to 1048576), got %q", mb)
		}
		maxBytes = int64(n) << 20
	}
	return maxFiles, maxBytes, nil
}

// defaultTrustedProxies are the loopback and private networks a reverse proxy in front of the API
// (the web container, a host proxy) reaches it from.
var defaultTrustedProxies = []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "::1/128", "fc00::/7"}

// trustedProxies parses TRUSTED_PROXIES: empty for the private networks, "none" to trust no proxy,
// or a comma-separated list of addresses or networks.
func trustedProxies(v string) ([]string, error) {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "":
		return defaultTrustedProxies, nil
	case "none":
		return nil, nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(p); err != nil && net.ParseIP(p) == nil {
			return nil, fmt.Errorf("TRUSTED_PROXIES: %q is not an address or network", p)
		}
		out = append(out, p)
	}
	return out, nil
}
