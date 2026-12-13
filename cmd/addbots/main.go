// Command addbots promotes your AuroraPlay primary + MULTI_TOKENS worker bots
// as Admins in any private Telegram channel or group in one command.
//
// First run prompts once for your Telegram phone number, login OTP (and optional 2FA password)
// and saves an encrypted local session in your OS user config directory so subsequent channels
// require only `-channel -100...`.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"

	tginternal "tg-dirl/internal/tg"
)

type configOpts struct {
	apiID        int
	apiHash      string
	channelRef   string
	botsArg      string
	tokensArg    string
	tokensFile   string
	envFiles     string
	sessionPath  string
	phone        string
	delay        time.Duration
	listChannels bool
	statsOnly    bool
	dryRun       bool
}

func defaultSessionPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	primary := filepath.Join(dir, "auroraplay", "addbots.session.json")
	if _, statErr := os.Stat(primary); statErr == nil {
		return primary
	}
	legacy := filepath.Join(dir, "auroraflix", "addbots.session.json")
	if _, statErr := os.Stat(legacy); statErr == nil {
		return legacy
	}
	return primary
}

func main() {
	var opts configOpts
	flag.IntVar(&opts.apiID, "api-id", 0, "Telegram API_ID (defaults to API_ID from environment or .env)")
	flag.StringVar(&opts.apiHash, "api-hash", "", "Telegram API_HASH (defaults to API_HASH from environment or .env)")
	flag.StringVar(&opts.channelRef, "channel", "", "Target private channel ID (-100...), group ID (-...), @username, or invite link (t.me/+...)")
	flag.StringVar(&opts.botsArg, "bots", "", "Comma-separated bot @usernames (e.g. @aurorafiles_bot,@worker2)")
	flag.StringVar(&opts.tokensArg, "tokens", "", "Comma-separated bot tokens (optional; usernames resolved via getMe)")
	flag.StringVar(&opts.tokensFile, "tokens-file", "", "Optional text file containing bot tokens and/or @usernames")
	flag.StringVar(&opts.envFiles, "env", ".env,.env.koyeb,.env.koyeb.worker", "Comma-separated .env files to load API_ID/API_HASH/BOT_TOKEN/MULTI_TOKENS from")
	flag.StringVar(&opts.sessionPath, "session", defaultSessionPath(), "Path to persistent Telegram user session JSON")
	flag.StringVar(&opts.phone, "phone", "", "Optional Telegram phone number (international format, e.g. +91...)")
	flag.DurationVar(&opts.delay, "delay", 1500*time.Millisecond, "Delay between bot promotions to stay clear of Telegram rate limits")
	flag.BoolVar(&opts.listChannels, "list-channels", false, "List your channels/groups and their IDs, then exit")
	flag.BoolVar(&opts.statsOnly, "stats", false, "Print file/video/message counts for -channel (supports comma-separated IDs) and exit")
	flag.BoolVar(&opts.dryRun, "dry-run", false, "Resolve channel and bots without editing channel admins")
	flag.Parse()

	if !opts.listChannels && strings.TrimSpace(opts.channelRef) == "" {
		fmt.Fprintln(os.Stderr, "Error: -channel (-100..., @username, or t.me/+...) or -list-channels is required.")
		flag.Usage()
		os.Exit(2)
	}

	envValues := loadEnvValues(splitList(opts.envFiles))
	if opts.apiID <= 0 {
		rawID := firstNonEmpty(os.Getenv("API_ID"), envValues["API_ID"])
		if id, err := strconv.Atoi(strings.TrimSpace(rawID)); err == nil {
			opts.apiID = id
		}
	}
	if strings.TrimSpace(opts.apiHash) == "" {
		opts.apiHash = strings.TrimSpace(firstNonEmpty(os.Getenv("API_HASH"), envValues["API_HASH"]))
	}
	if opts.apiID <= 0 || opts.apiHash == "" {
		fmt.Fprintln(os.Stderr, "Error: API_ID and API_HASH are required (set in .env, environment, or -api-id / -api-hash flags).")
		os.Exit(2)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	var botUsernames []string
	if !opts.listChannels && !opts.statsOnly {
		var err error
		botUsernames, err = collectAndResolveBots(ctx, opts, envValues)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error resolving bots: %v\n", err)
			os.Exit(1)
		}
		if len(botUsernames) == 0 {
			fmt.Fprintln(os.Stderr, "Error: no bot usernames or tokens found. Pass -bots @bot1,@bot2 or -tokens-file bots.txt or set BOT_TOKEN/MULTI_TOKENS in .env files.")
			os.Exit(1)
		}
		fmt.Printf("Resolved %d unique bot(s): %s\n", len(botUsernames), formatMentions(botUsernames))
	}

	if err := os.MkdirAll(filepath.Dir(opts.sessionPath), 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not create session dir: %v\n", err)
	}

	client := telegram.NewClient(opts.apiID, opts.apiHash, telegram.Options{
		SessionStorage: &session.FileStorage{Path: opts.sessionPath},
	})

	stdin := bufio.NewReader(os.Stdin)
	authImpl := &terminalAuth{
		defaultPhone: strings.TrimSpace(opts.phone),
		reader:       stdin,
	}

	err := client.Run(ctx, func(ctx context.Context) error {
		status, sErr := client.Auth().Status(ctx)
		if sErr != nil {
			return fmt.Errorf("check auth status: %w", sErr)
		}
		if !status.Authorized {
			fmt.Printf("Signing into Telegram (session will be saved to %s)\n", opts.sessionPath)
			flow := auth.NewFlow(authImpl, auth.SendCodeOptions{})
			if fErr := client.Auth().IfNecessary(ctx, flow); fErr != nil {
				return fmt.Errorf("telegram login failed: %w", fErr)
			}
		}

		api := client.API()
		me, mErr := client.Self(ctx)
		if mErr == nil && me != nil {
			fmt.Printf("Logged in as: %s (@%s, id=%d)\n", strings.TrimSpace(me.FirstName+" "+me.LastName), me.Username, me.ID)
		}

		if opts.listChannels {
			targets, fErr := tginternal.FetchDialogTargets(ctx, api)
			if fErr != nil {
				return fErr
			}
			if len(targets) == 0 {
				fmt.Println("No channels or groups found in your recent dialogs.")
				return nil
			}
			fmt.Printf("Found %d chat(s):\n", len(targets))
			for _, t := range targets {
				u := ""
				if t.Username != "" {
					u = " @" + t.Username
				}
				fmt.Printf("  %-15d  %-10s %-7s  %s%s\n", t.ChatID, "["+t.Kind+"]", "["+t.Role+"]", t.Title, u)
			}
			return nil
		}

		if opts.statsOnly {
			stats, sErr := tginternal.FetchChatStats(ctx, api, splitList(opts.channelRef))
			if sErr != nil {
				return sErr
			}
			for _, st := range stats {
				if st.Error != "" {
					fmt.Printf("  %s -> ERROR: %s\n", st.RawInput, st.Error)
					continue
				}
				fmt.Printf("%-16d  %-26q  posts=%d  top_id=%d  files=%d  videos=%d  photos=%d\n",
					st.ChatID, st.Title, st.Posts, st.TopID, st.Files, st.Videos, st.Photos)
			}
			return nil
		}

		target, cErr := tginternal.ResolveTargetChat(ctx, api, opts.channelRef)
		if cErr != nil {
			return fmt.Errorf("resolve target channel %q: %w", opts.channelRef, cErr)
		}
		fmt.Printf("Target Chat: %q (%d, %s)\n", target.Title, target.ChatID, target.Kind)

		if opts.dryRun {
			fmt.Println("Dry run complete — no channel permissions were modified.")
			return nil
		}

		res := tginternal.PromoteBotsWithClient(ctx, api, []tginternal.AdminChatTarget{*target}, botUsernames, opts.delay, func(line string) {
			fmt.Println(line)
		})
		if res.FreshSessionBlocked {
			return tginternal.ErrFreshSessionForbidden
		}
		fmt.Printf("\nDone! Processed %d outcomes on %d.\n", len(res.Outcomes), target.ChatID)
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed: %v\n", err)
		os.Exit(1)
	}
}

type terminalAuth struct {
	defaultPhone string
	reader       *bufio.Reader
}

func (a *terminalAuth) prompt(label string) (string, error) {
	fmt.Print(label)
	line, err := a.reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (a *terminalAuth) Phone(_ context.Context) (string, error) {
	if a.defaultPhone != "" {
		return a.defaultPhone, nil
	}
	return a.prompt("Enter Telegram phone number (e.g. +919876543210): ")
}

func (a *terminalAuth) Code(_ context.Context, _ *tg.AuthSentCode) (string, error) {
	return a.prompt("Enter Telegram OTP code: ")
}

func (a *terminalAuth) Password(_ context.Context) (string, error) {
	return a.prompt("Enter Telegram 2FA password: ")
}

func (a *terminalAuth) AcceptTermsOfService(_ context.Context, _ tg.HelpTermsOfService) error {
	return nil
}

func (a *terminalAuth) SignUp(_ context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, errors.New("account does not exist; Telegram sign-up via CLI is disabled")
}

func collectAndResolveBots(ctx context.Context, opts configOpts, envValues map[string]string) ([]string, error) {
	var rawTokens []string
	var usernames []string
	seenUser := make(map[string]struct{})
	seenTok := make(map[string]struct{})

	addUser := func(u string) {
		u = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(u), "\uFEFF"))
		u = strings.TrimSpace(strings.TrimPrefix(u, "@"))
		u = strings.TrimPrefix(u, "https://t.me/")
		u = strings.TrimPrefix(u, "t.me/")
		u = strings.Trim(u, "/")
		if u == "" {
			return
		}
		k := strings.ToLower(u)
		if _, ok := seenUser[k]; !ok {
			seenUser[k] = struct{}{}
			usernames = append(usernames, u)
		}
	}
	addToken := func(tok string) {
		tok = strings.TrimSpace(tok)
		if _, ok := seenTok[tok]; !ok {
			seenTok[tok] = struct{}{}
			rawTokens = append(rawTokens, tok)
		}
	}
	ingestBlob := func(blob string) {
		validToks, nonToks := tginternal.ParseBotTokens(blob)
		for _, tok := range validToks {
			addToken(tok)
		}
		for _, item := range nonToks {
			item = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(item), "\uFEFF"))
			if item == "" || strings.HasPrefix(item, "#") {
				continue
			}
			addUser(item)
		}
	}

	for _, b := range splitList(opts.botsArg) {
		addUser(b)
	}
	validFlagToks, _ := tginternal.ParseBotTokens(opts.tokensArg)
	for _, tok := range validFlagToks {
		addToken(tok)
	}
	for _, key := range []string{"BOT_TOKEN", "MULTI_TOKENS"} {
		ingestBlob(os.Getenv(key))
		ingestBlob(envValues[key])
	}
	if strings.TrimSpace(opts.tokensFile) != "" {
		raw, err := os.ReadFile(opts.tokensFile)
		if err != nil {
			return nil, fmt.Errorf("read -tokens-file: %w", err)
		}
		ingestBlob(string(raw))
	}

	if len(rawTokens) > 0 {
		resolved := tginternal.ResolveBotTokens(ctx, rawTokens)
		for _, rb := range resolved {
			if rb.Valid && rb.Username != "" {
				addUser(rb.Username)
			}
		}
	}
	return usernames, nil
}

func loadEnvValues(paths []string) map[string]string {
	merged := make(map[string]string)
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			idx := strings.IndexByte(line, '=')
			if idx <= 0 {
				continue
			}
			k := strings.TrimSpace(line[:idx])
			v := strings.TrimSpace(line[idx+1:])
			v = strings.Trim(v, `"'`)
			if (k == "MULTI_TOKENS" || k == "BOT_TOKEN") && merged[k] != "" && v != "" {
				merged[k] += "," + v
			} else if merged[k] == "" && v != "" {
				merged[k] = v
			}
		}
	}
	return merged
}

func splitList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ';' || r == ' ' || r == '\t'
	})
	var out []string
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func formatMentions(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "@" + n
	}
	return strings.Join(out, ", ")
}
