package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxMailLogEntries = 50
	defaultMailDialTO = 10 * time.Second
)

// Config holds resolved plaintext SMTP credentials and policy (never serialize Password to JSON/logs!).
type Config struct {
	Enabled       bool
	Preset        string // gmail | outlook | zoho | custom
	Host          string
	Port          int
	TLSMode       string // starttls | tls
	Username      string
	Password      string // Already decrypted; spaces auto-stripped for Gmail App Passwords
	FromName      string
	FromEmail     string
	Recipients    []string
	SubjectPrefix string
	CooldownMin   int
	BrandName     string
	AdminURL      string
}

// DiagnosticStep captures one phase of an interactive SMTP verification run.
type DiagnosticStep struct {
	Step    string `json:"step"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// DeliveryRecord records one outbound mail attempt in the in-memory ring buffer.
type DeliveryRecord struct {
	Timestamp  time.Time `json:"ts"`
	Event      string    `json:"event"`
	Recipients string    `json:"recipients"`
	Subject    string    `json:"subject"`
	OK         bool      `json:"ok"`
	RTTMS      int64     `json:"rtt_ms"`
	Error      string    `json:"error,omitempty"`
}

// EmailMessage describes one rendered email payload.
type EmailMessage struct {
	Event       string
	Badge       string
	BadgeColor  string // ok | warn | err | brand
	Title       string
	Subtitle    string
	Rows        [][2]string
	CTAText     string
	CTAURL      string
	PlainExtra  string
	SubjectBody string
}

// Mailer dispatches non-blocking SMTP emails (STARTTLS on 587 or implicit TLS on 465) with zero external SDKs.
type Mailer struct {
	mu       sync.RWMutex
	cfgFn    func() Config
	log      []DeliveryRecord
	queue    chan EmailMessage
	dialFn   func(ctx context.Context, network, addr string) (net.Conn, error)
	nowFn    func() time.Time
	started  bool
	stopOnce sync.Once
	stopCh   chan struct{}
}

// NewMailer constructs an asynchronous SMTP dispatcher reading fresh Config from cfgFn.
func NewMailer(cfgFn func() Config) *Mailer {
	return &Mailer{
		cfgFn:  cfgFn,
		log:    make([]DeliveryRecord, 0, maxMailLogEntries),
		queue:  make(chan EmailMessage, 64),
		dialFn: (&net.Dialer{Timeout: defaultMailDialTO}).DialContext,
		nowFn:  time.Now,
		stopCh: make(chan struct{}),
	}
}

// Start launches the single bounded background SMTP worker goroutine.
func (m *Mailer) Start(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.mu.Unlock()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.stopCh:
				return
			case msg := <-m.queue:
				sCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				_, _ = m.SendSync(sCtx, m.currentConfig(), msg)
				cancel()
			}
		}
	}()
}

// Enqueue schedules msg asynchronously without blocking HTTP handlers or registration calls.
func (m *Mailer) Enqueue(msg EmailMessage) bool {
	if m == nil {
		return false
	}
	cfg := m.currentConfig()
	if !cfg.Enabled || len(cfg.Recipients) == 0 || strings.TrimSpace(cfg.Host) == "" {
		return false
	}
	select {
	case m.queue <- msg:
		return true
	default:
		return false
	}
}

// Logs returns the most recent delivery records (newest first).
func (m *Mailer) Logs() []DeliveryRecord {
	if m == nil {
		return []DeliveryRecord{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]DeliveryRecord, len(m.log))
	copy(out, m.log)
	return out
}

func (m *Mailer) recordLog(rec DeliveryRecord) {
	m.mu.Lock()
	m.log = append([]DeliveryRecord{rec}, m.log...)
	if len(m.log) > maxMailLogEntries {
		m.log = m.log[:maxMailLogEntries]
	}
	m.mu.Unlock()
}

func (m *Mailer) currentConfig() Config {
	if m == nil || m.cfgFn == nil {
		return Config{}
	}
	return normalizeConfig(m.cfgFn())
}

// NormalizeAppPassword strips whitespace from Google's 16-char App Passwords cleanly.
func NormalizeAppPassword(raw string) string {
	return strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
}

// SanitizeHeader removes CR/LF characters to prevent SMTP header injection.
func SanitizeHeader(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func normalizeConfig(c Config) Config {
	c.Preset = strings.ToLower(strings.TrimSpace(c.Preset))
	c.Host = SanitizeHeader(c.Host)
	if c.Host == "" {
		switch c.Preset {
		case "gmail":
			c.Host = "smtp.gmail.com"
		case "outlook":
			c.Host = "smtp.office365.com"
		case "zoho":
			c.Host = "smtp.zoho.com"
		}
	}
	if c.Port <= 0 || c.Port > 65535 {
		c.Port = 587
	}
	c.TLSMode = strings.ToLower(strings.TrimSpace(c.TLSMode))
	if c.TLSMode == "" {
		if c.Port == 465 {
			c.TLSMode = "tls"
		} else {
			c.TLSMode = "starttls"
		}
	}
	c.Username = SanitizeHeader(c.Username)
	c.Password = NormalizeAppPassword(c.Password)
	c.FromName = SanitizeHeader(c.FromName)
	if c.FromName == "" {
		if c.BrandName != "" {
			c.FromName = SanitizeHeader(c.BrandName) + " Alerts"
		} else {
			c.FromName = "AuroraPlay Alerts"
		}
	}
	c.FromEmail = SanitizeHeader(c.FromEmail)
	if c.FromEmail == "" {
		c.FromEmail = c.Username
	}
	c.SubjectPrefix = SanitizeHeader(c.SubjectPrefix)
	if c.SubjectPrefix == "" {
		c.SubjectPrefix = "[AuroraPlay]"
	}
	cleanRec := make([]string, 0, len(c.Recipients))
	for _, r := range c.Recipients {
		addr := SanitizeHeader(r)
		if addr != "" && strings.Contains(addr, "@") && !strings.ContainsAny(addr, "<>;,") {
			cleanRec = append(cleanRec, addr)
		}
	}
	c.Recipients = cleanRec
	return c
}

// ParseRecipients splits comma/newline/semicolon-separated emails into a sanitized list.
func ParseRecipients(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool)
	for _, p := range parts {
		addr := SanitizeHeader(p)
		key := strings.ToLower(addr)
		if addr != "" && strings.Contains(addr, "@") && !seen[key] {
			seen[key] = true
			out = append(out, addr)
		}
	}
	return out
}

// SendSync delivers msg synchronously using cfg and returns step-by-step SMTP diagnostics (secrets masked).
func (m *Mailer) SendSync(ctx context.Context, rawCfg Config, msg EmailMessage) ([]DiagnosticStep, error) {
	cfg := normalizeConfig(rawCfg)
	steps := make([]DiagnosticStep, 0, 5)
	start := m.nowFn().UTC()
	subject := SanitizeHeader(strings.TrimSpace(cfg.SubjectPrefix + " " + msg.SubjectBody))
	recSummary := strings.Join(cfg.Recipients, ", ")
	if len(cfg.Recipients) > 2 {
		recSummary = fmt.Sprintf("%s, +%d", cfg.Recipients[0], len(cfg.Recipients)-1)
	}

	fail := func(stepName string, err error) ([]DiagnosticStep, error) {
		safeErr := redactSecret(err.Error(), cfg.Password)
		steps = append(steps, DiagnosticStep{Step: stepName, OK: false, Message: safeErr})
		m.recordLog(DeliveryRecord{
			Timestamp:  start,
			Event:      msg.Event,
			Recipients: recSummary,
			Subject:    subject,
			OK:         false,
			RTTMS:      time.Since(start).Milliseconds(),
			Error:      safeErr,
		})
		return steps, errors.New(safeErr)
	}

	if cfg.Host == "" {
		return fail("CONFIG", errors.New("SMTP host is empty"))
	}
	if cfg.FromEmail == "" || !strings.Contains(cfg.FromEmail, "@") {
		return fail("CONFIG", errors.New("sender email / Gmail address is missing"))
	}
	if len(cfg.Recipients) == 0 {
		return fail("CONFIG", errors.New("at least one valid recipient email is required"))
	}
	if cfg.Username != "" && cfg.Password == "" {
		return fail("CONFIG", errors.New("SMTP password / Gmail App Password is empty"))
	}

	// 1. DNS check
	dnsStart := time.Now()
	if net.ParseIP(cfg.Host) == nil {
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, cfg.Host)
		if err != nil || len(ips) == 0 {
			if err == nil {
				err = errors.New("host resolved to zero IP addresses")
			}
			return fail("DNS", err)
		}
		steps = append(steps, DiagnosticStep{
			Step:    "DNS",
			OK:      true,
			Message: fmt.Sprintf("Resolved %s → %s (%dms)", cfg.Host, ips[0].IP.String(), time.Since(dnsStart).Milliseconds()),
		})
	} else {
		steps = append(steps, DiagnosticStep{Step: "DNS", OK: true, Message: "Using literal IP " + cfg.Host})
	}

	// 2. TCP dial
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	tcpStart := time.Now()
	conn, err := m.dialFn(ctx, "tcp", addr)
	if err != nil {
		return fail("TCP", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(defaultMailDialTO))
	}
	steps = append(steps, DiagnosticStep{
		Step:    "TCP",
		OK:      true,
		Message: fmt.Sprintf("Connected %s (%dms)", addr, time.Since(tcpStart).Milliseconds()),
	})

	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	var client *smtp.Client
	if cfg.TLSMode == "tls" || cfg.Port == 465 {
		tConn := tls.Client(conn, tlsCfg)
		if err := tConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return fail("TLS", err)
		}
		steps = append(steps, DiagnosticStep{Step: "TLS", OK: true, Message: "Implicit TLS handshake verified"})
		client, err = smtp.NewClient(tConn, cfg.Host)
		if err != nil {
			_ = tConn.Close()
			return fail("SMTP", err)
		}
	} else {
		client, err = smtp.NewClient(conn, cfg.Host)
		if err != nil {
			_ = conn.Close()
			return fail("SMTP", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				_ = client.Close()
				return fail("STARTTLS", err)
			}
			steps = append(steps, DiagnosticStep{Step: "STARTTLS", OK: true, Message: "STARTTLS upgrade verified"})
		} else {
			steps = append(steps, DiagnosticStep{Step: "STARTTLS", OK: true, Message: "Server did not advertise STARTTLS (plain local relay)"})
		}
	}
	defer client.Close()

	// 4. AUTH
	if cfg.Username != "" && cfg.Password != "" {
		auth := smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fail("AUTH", err)
		}
		steps = append(steps, DiagnosticStep{Step: "AUTH", OK: true, Message: fmt.Sprintf("PLAIN auth succeeded for %s (password masked)", cfg.Username)})
	}

	// 5. Deliver MIME multipart/alternative (plaintext + HTML)
	mimeBody := BuildMIME(cfg, subject, msg)
	if err := client.Mail(cfg.FromEmail); err != nil {
		return fail("SENT", err)
	}
	for _, rcpt := range cfg.Recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fail("SENT", err)
		}
	}
	wc, err := client.Data()
	if err != nil {
		return fail("SENT", err)
	}
	if _, err := wc.Write(mimeBody); err != nil {
		_ = wc.Close()
		return fail("SENT", err)
	}
	if err := wc.Close(); err != nil {
		return fail("SENT", err)
	}
	_ = client.Quit()

	rtt := time.Since(start).Milliseconds()
	steps = append(steps, DiagnosticStep{
		Step:    "SENT",
		OK:      true,
		Message: fmt.Sprintf("Delivered to %s (%dms)", recSummary, rtt),
	})
	m.recordLog(DeliveryRecord{
		Timestamp:  start,
		Event:      msg.Event,
		Recipients: recSummary,
		Subject:    subject,
		OK:         true,
		RTTMS:      rtt,
	})
	return steps, nil
}

// BuildMIME renders a clean multipart/alternative plaintext + responsive HTML email.
func BuildMIME(cfg Config, subject string, msg EmailMessage) []byte {
	const boundary = "aurora-smtp-boundary-v1"
	fromHdr := fmt.Sprintf("%s <%s>", SanitizeHeader(cfg.FromName), SanitizeHeader(cfg.FromEmail))
	toHdr := strings.Join(cfg.Recipients, ", ")
	brand := cfg.BrandName
	if strings.TrimSpace(brand) == "" {
		brand = "AuroraPlay"
	}

	var plain strings.Builder
	plain.WriteString(msg.Title + "\n")
	if msg.Subtitle != "" {
		plain.WriteString(msg.Subtitle + "\n")
	}
	plain.WriteString("\n")
	for _, r := range msg.Rows {
		plain.WriteString(fmt.Sprintf("%s: %s\n", r[0], r[1]))
	}
	if msg.PlainExtra != "" {
		plain.WriteString("\n" + msg.PlainExtra + "\n")
	}
	if msg.CTAURL != "" {
		plain.WriteString("\n" + msg.CTAURL + "\n")
	}

	badgeBg, badgeFg := "rgba(212,175,55,0.16)", "#e5c65c"
	switch msg.BadgeColor {
	case "ok":
		badgeBg, badgeFg = "rgba(52,211,153,0.16)", "#34d399"
	case "warn":
		badgeBg, badgeFg = "rgba(251,191,36,0.16)", "#fbbf24"
	case "err":
		badgeBg, badgeFg = "rgba(248,113,113,0.16)", "#f87171"
	}
	badgeLabel := html.EscapeString(strings.ToUpper(msg.Badge))
	if badgeLabel == "" {
		badgeLabel = "ALERT"
	}

	var rowsHTML strings.Builder
	for _, r := range msg.Rows {
		rowsHTML.WriteString(fmt.Sprintf(
			`<tr><td style="padding:8px 0;color:#8b8b95;font-size:12px;border-bottom:1px solid #1f1f27;">%s</td><td style="padding:8px 0;color:#f4f4f5;font-size:12px;font-family:ui-monospace,Menlo,monospace;text-align:right;border-bottom:1px solid #1f1f27;">%s</td></tr>`,
			html.EscapeString(r[0]), html.EscapeString(r[1]),
		))
	}
	ctaHTML := ""
	if msg.CTAURL != "" {
		ctaText := msg.CTAText
		if ctaText == "" {
			ctaText = "Open Control Plane"
		}
		ctaHTML = fmt.Sprintf(
			`<div style="margin-top:18px;"><a href="%s" style="display:inline-block;padding:10px 16px;background:#f4f4f5;color:#09090b;text-decoration:none;border-radius:8px;font-size:12px;font-weight:700;">%s &rarr;</a></div>`,
			html.EscapeString(msg.CTAURL), html.EscapeString(ctaText),
		)
	}

	htmlBody := fmt.Sprintf(`<!DOCTYPE html><html><body style="margin:0;padding:24px;background:#09090b;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#f4f4f5;">
<div style="max-width:540px;margin:0 auto;background:#101014;border:1px solid #24242e;border-radius:14px;overflow:hidden;">
  <div style="padding:14px 20px;background:#14141a;border-bottom:1px solid #24242e;display:flex;justify-content:space-between;align-items:center;">
    <span style="font-weight:700;font-size:13px;"><span style="color:#d4af37;">&#9654;</span> %s</span>
    <span style="padding:3px 9px;border-radius:999px;font-size:10px;font-weight:700;background:%s;color:%s;">%s</span>
  </div>
  <div style="padding:20px;">
    <div style="font-size:16px;font-weight:700;margin-bottom:6px;">%s</div>
    <div style="font-size:13px;color:#a1a1aa;margin-bottom:14px;line-height:1.5;">%s</div>
    <table style="width:100%%;border-collapse:collapse;">%s</table>
    %s
  </div>
</div></body></html>`,
		html.EscapeString(brand), badgeBg, badgeFg, badgeLabel,
		html.EscapeString(msg.Title), html.EscapeString(msg.Subtitle),
		rowsHTML.String(), ctaHTML,
	)

	var out strings.Builder
	out.WriteString("From: " + fromHdr + "\r\n")
	out.WriteString("To: " + toHdr + "\r\n")
	out.WriteString("Subject: " + SanitizeHeader(subject) + "\r\n")
	out.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	out.WriteString("MIME-Version: 1.0\r\n")
	out.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	out.WriteString("--" + boundary + "\r\n")
	out.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n\r\n")
	out.WriteString(plain.String() + "\r\n")
	out.WriteString("--" + boundary + "\r\n")
	out.WriteString("Content-Type: text/html; charset=\"utf-8\"\r\n\r\n")
	out.WriteString(htmlBody + "\r\n")
	out.WriteString("--" + boundary + "--\r\n")
	return []byte(out.String())
}

func redactSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "[REDACTED]")
}
