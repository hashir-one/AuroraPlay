package config

import (
	"errors"
	"strings"

	tgcrypto "tg-dirl/internal/crypto"
)

// SMTPAlertRules controls which events fire outbound email notifications.
type SMTPAlertRules struct {
	UserSignup  bool `json:"user_signup"`
	NodeOffline bool `json:"node_offline"`
	DiskRAMCPU  bool `json:"disk_ram_cpu"`
	ClockSkew   bool `json:"clock_skew"`
	TLSExpiry   bool `json:"tls_expiry"`
	FloodWait   bool `json:"flood_wait"`
	CDRollout   bool `json:"cd_rollout"`
	DailyDigest bool `json:"daily_digest"`
}

// DefaultSMTPAlertRules enables high-value incident, signup, and CD rules by default once SMTP is turned on.
func DefaultSMTPAlertRules() SMTPAlertRules {
	return SMTPAlertRules{
		UserSignup:  true,
		NodeOffline: true,
		DiskRAMCPU:  true,
		ClockSkew:   true,
		TLSExpiry:   true,
		FloodWait:   true,
		CDRollout:   true,
		DailyDigest: false,
	}
}

// SMTPSettingsSnapshot is the safe, secret-redacted SMTP configuration exposed to the Admin UI.
type SMTPSettingsSnapshot struct {
	Enabled            bool           `json:"enabled"`
	Preset             string         `json:"preset"`
	Host               string         `json:"host"`
	Port               int            `json:"port"`
	TLSMode            string         `json:"tls_mode"`
	Username           string         `json:"username"`
	PasswordConfigured bool           `json:"password_configured"`
	FromName           string         `json:"from_name"`
	FromEmail          string         `json:"from_email"`
	Recipients         string         `json:"recipients"`
	SubjectPrefix      string         `json:"subject_prefix"`
	CooldownMin        int            `json:"cooldown_min"`
	Rules              SMTPAlertRules `json:"rules"`
}

// SMTPSettingsPatch updates any non-nil SMTP field atomically.
type SMTPSettingsPatch struct {
	Enabled       *bool           `json:"enabled,omitempty"`
	Preset        *string         `json:"preset,omitempty"`
	Host          *string         `json:"host,omitempty"`
	Port          *int            `json:"port,omitempty"`
	TLSMode       *string         `json:"tls_mode,omitempty"`
	Username      *string         `json:"username,omitempty"`
	Password      *string         `json:"password,omitempty"`
	ClearPassword *bool           `json:"clear_password,omitempty"`
	FromName      *string         `json:"from_name,omitempty"`
	FromEmail     *string         `json:"from_email,omitempty"`
	Recipients    *string         `json:"recipients,omitempty"`
	SubjectPrefix *string         `json:"subject_prefix,omitempty"`
	CooldownMin   *int            `json:"cooldown_min,omitempty"`
	Rules         *SMTPAlertRules `json:"rules,omitempty"`
}

// ResolvedSMTP holds plaintext credentials strictly inside server memory for outbound SMTP delivery.
type ResolvedSMTP struct {
	Snapshot SMTPSettingsSnapshot
	Password string
}

func (c *Config) effectiveSMTPLocked() SMTPSettingsSnapshot {
	if !c.smtpRulesSet {
		c.SMTPAlertRules = DefaultSMTPAlertRules()
		c.smtpRulesSet = true
	}
	preset := strings.ToLower(strings.TrimSpace(c.SMTPPreset))
	if preset == "" {
		preset = "gmail"
	}
	host := strings.TrimSpace(c.SMTPHost)
	if host == "" {
		switch preset {
		case "gmail":
			host = "smtp.gmail.com"
		case "outlook":
			host = "smtp.office365.com"
		case "zoho":
			host = "smtp.zoho.com"
		}
	}
	port := c.SMTPPort
	if port <= 0 || port > 65535 {
		port = 587
	}
	tlsMode := strings.ToLower(strings.TrimSpace(c.SMTPTLSMode))
	if tlsMode != "tls" && tlsMode != "starttls" {
		if port == 465 {
			tlsMode = "tls"
		} else {
			tlsMode = "starttls"
		}
	}
	cd := c.SMTPCooldownMin
	if cd < 1 {
		cd = 30
	} else if cd > 1440 {
		cd = 1440
	}
	prefix := strings.TrimSpace(c.SMTPSubjectPrefix)
	if prefix == "" {
		prefix = "[" + c.effectiveBrandLocked() + "]"
	}
	return SMTPSettingsSnapshot{
		Enabled:            c.SMTPEnabled,
		Preset:             preset,
		Host:               host,
		Port:               port,
		TLSMode:            tlsMode,
		Username:           strings.TrimSpace(c.SMTPUsername),
		PasswordConfigured: strings.TrimSpace(c.SMTPPasswordEnc) != "",
		FromName:           strings.TrimSpace(c.SMTPFromName),
		FromEmail:          strings.TrimSpace(c.SMTPFromEmail),
		Recipients:         strings.TrimSpace(c.SMTPRecipients),
		SubjectPrefix:      prefix,
		CooldownMin:        cd,
		Rules:              c.SMTPAlertRules,
	}
}

func (c *Config) applySMTPPatchLocked(p *SMTPSettingsPatch) error {
	if p == nil {
		return nil
	}
	if p.Enabled != nil {
		c.SMTPEnabled = *p.Enabled
	}
	if p.Preset != nil {
		switch pr := strings.ToLower(strings.TrimSpace(*p.Preset)); pr {
		case "gmail", "outlook", "zoho", "custom":
			c.SMTPPreset = pr
		default:
			c.SMTPPreset = "custom"
		}
	}
	if p.Host != nil {
		c.SMTPHost = strings.TrimSpace(*p.Host)
	}
	if p.Port != nil {
		if *p.Port < 1 || *p.Port > 65535 {
			return errors.New("smtp port must be 1-65535")
		}
		c.SMTPPort = *p.Port
	}
	if p.TLSMode != nil {
		switch m := strings.ToLower(strings.TrimSpace(*p.TLSMode)); m {
		case "tls", "starttls":
			c.SMTPTLSMode = m
		default:
			return errors.New("smtp tls_mode must be starttls or tls")
		}
	}
	if p.Username != nil {
		c.SMTPUsername = strings.TrimSpace(*p.Username)
	}
	if p.FromName != nil {
		c.SMTPFromName = strings.TrimSpace(*p.FromName)
	}
	if p.FromEmail != nil {
		c.SMTPFromEmail = strings.TrimSpace(*p.FromEmail)
	}
	if p.Recipients != nil {
		c.SMTPRecipients = strings.TrimSpace(*p.Recipients)
	}
	if p.SubjectPrefix != nil {
		c.SMTPSubjectPrefix = strings.TrimSpace(*p.SubjectPrefix)
	}
	if p.CooldownMin != nil {
		if *p.CooldownMin < 1 || *p.CooldownMin > 1440 {
			return errors.New("smtp cooldown_min must be 1-1440")
		}
		c.SMTPCooldownMin = *p.CooldownMin
	}
	if p.Rules != nil {
		c.SMTPAlertRules = *p.Rules
		c.smtpRulesSet = true
	}
	if p.ClearPassword != nil && *p.ClearPassword {
		c.SMTPPasswordEnc = ""
	}
	if p.Password != nil {
		cleaned := strings.ReplaceAll(strings.TrimSpace(*p.Password), " ", "")
		if cleaned != "" {
			if len(c.SecretKey) == 0 {
				return errors.New("SECRET_KEY is required to seal SMTP password")
			}
			enc, err := tgcrypto.EncryptSecretAESGCM(c.SecretKey, cleaned)
			if err != nil {
				return err
			}
			c.SMTPPasswordEnc = enc
		}
	}
	return nil
}

// GetResolvedSMTP decrypts the stored SMTP password strictly in memory for sending mail.
func (c *Config) GetResolvedSMTP() ResolvedSMTP {
	c.mu.RLock()
	snap := c.effectiveSMTPLocked()
	enc := c.SMTPPasswordEnc
	key := append([]byte(nil), c.SecretKey...)
	c.mu.RUnlock()

	pwd := ""
	if enc != "" && len(key) > 0 {
		if dec, err := tgcrypto.DecryptSecretAESGCM(key, enc); err == nil {
			pwd = dec
		}
	}
	return ResolvedSMTP{Snapshot: snap, Password: pwd}
}

// GetSMTPAlertRules returns the current alert trigger toggles safely.
func (c *Config) GetSMTPAlertRules() (enabled bool, cooldownMin int, rules SMTPAlertRules) {
	c.mu.RLock()
	snap := c.effectiveSMTPLocked()
	c.mu.RUnlock()
	return snap.Enabled, snap.CooldownMin, snap.Rules
}
