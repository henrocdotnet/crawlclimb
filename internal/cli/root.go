// Package cli implements the crawlclimb command tree.
//
// Output contract (see CLAUDE.md): stdout carries only the payload
// (HTML, markdown, JSON, metadata block); stderr carries one-line
// summaries and errors. With --json every result is one JSON object per
// line (NDJSON). Exit codes: 0 success, 1 request failure, 2 usage error,
// 3 configuration error.
package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/henryrivera/crawlclimb/internal/crawlbase"
)

// Exit codes.
const (
	ExitOK      = 0
	ExitRequest = 1
	ExitUsage   = 2
	ExitConfig  = 3
)

// Default limits shared by commands.
const (
	DefaultMarkdownMaxChars = 50000
	DefaultConcurrency      = 4
	MaxConcurrency          = 20
	DefaultMaxDimension     = 8000
)

// App carries process-wide state shared by every command: IO streams,
// global flag values, and the client factory (swappable in tests).
type App struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	Version string
	SkillMD []byte // SKILL.md, the document chat agents load
	// SkillFiles holds the companion files shipped next to SKILL.md
	// (e.g. TEST-PROMPT.md), keyed by file name.
	SkillFiles map[string][]byte

	// Global flags.
	JSON    bool
	Token   string
	JSToken string
	Timeout time.Duration
	Retries int
	Debug   bool
	Quiet   bool

	// ClientFactory builds the API client. Tests replace it with a fake.
	ClientFactory func(app *App) (Crawler, error)

	// IsTerminal reports whether stdin is an interactive terminal; nil
	// means "ask os.Stdin". Tests inject it to drive the agent picker.
	IsTerminal func() bool
	// LookPath finds an executable on PATH; nil means exec.LookPath.
	// Tests inject it so agent detection is hermetic.
	LookPath func(string) (string, error)

	client Crawler
	stdin  *bufio.Reader
}

// readLine reads one line from stdin through a reader shared by every
// prompt in the process, so a picker followed by a confirmation does not
// lose buffered input.
func (app *App) readLine() (string, error) {
	if app.stdin == nil {
		app.stdin = bufio.NewReader(app.Stdin)
	}
	return app.stdin.ReadString('\n')
}

// Main is the process entry point: parses args, runs the command tree,
// and returns the exit code. It never calls os.Exit itself.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer, version string, skill fs.FS) int {
	app := &App{
		Stdin:   stdin,
		Stdout:  stdout,
		Stderr:  stderr,
		Version: version,
	}
	app.SkillMD, app.SkillFiles = loadSkill(skill)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return Execute(ctx, app, args)
}

// loadSkill reads SKILL.md and every other regular file at the root of
// the embedded skill directory. A nil or unreadable FS yields nil values,
// which the skill commands report as "no skill embedded".
func loadSkill(skill fs.FS) ([]byte, map[string][]byte) {
	if skill == nil {
		return nil, nil
	}
	entries, err := fs.ReadDir(skill, ".")
	if err != nil {
		return nil, nil
	}
	var md []byte
	files := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := fs.ReadFile(skill, e.Name())
		if err != nil {
			continue
		}
		if e.Name() == skillFileName {
			md = data
			continue
		}
		files[e.Name()] = data
	}
	return md, files
}

// Execute runs the root command with the given args and returns the exit
// code. Errors are printed to app.Stderr as "crawlclimb: error: <msg>".
func Execute(ctx context.Context, app *App, args []string) int {
	root := NewRootCmd(app)
	root.SetArgs(args)
	root.SetIn(app.Stdin)
	root.SetOut(app.Stdout)
	root.SetErr(app.Stderr)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	code := ExitCode(err)
	// Errors already reported per item (e.g. a single failed URL) are
	// marked silent so the same message is not printed twice.
	var ee *exitError
	if errors.As(err, &ee) && ee.silent {
		return code
	}
	fmt.Fprintf(app.Stderr, "crawlclimb: error: %v\n", err)
	return code
}

// NewRootCmd constructs the command tree bound to app.
func NewRootCmd(app *App) *cobra.Command {
	root := &cobra.Command{
		Use:   "crawlclimb",
		Short: "Crawl the live web through Crawlbase from the command line",
		Long: `crawlclimb fetches live web pages through the Crawlbase API and prints
HTML, clean Markdown, or saves screenshots. It is designed for AI agents
running in a shell: stdout carries only the payload, diagnostics go to
stderr, and --json emits one JSON object per line.

Tokens are read from CRAWLBASE_TOKEN (normal) and CRAWLBASE_JS_TOKEN
(JavaScript rendering), or passed with --token / --js-token.

"crawlclimb install global" teaches the chat agents on this machine when
to reach for these commands; "crawlclimb install local" puts the same
skill in the current project, to be committed with it. See
"crawlclimb skill list".

Examples:
  crawlclimb install global
  crawlclimb install local
  crawlclimb markdown https://example.com
  crawlclimb crawl https://example.com -o page.html
  crawlclimb screenshot https://example.com -o shot.jpg
  crawlclimb crawl --store https://a.com https://b.com --json
  crawlclimb storage list --limit 20`,
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			HiddenDefaultCmd: true,
		},
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if app.Token == "" {
				app.Token = os.Getenv("CRAWLBASE_TOKEN")
			}
			if app.JSToken == "" {
				app.JSToken = os.Getenv("CRAWLBASE_JS_TOKEN")
			}
			if !app.Debug && os.Getenv("CRAWLCLIMB_DEBUG") != "" {
				app.Debug = true
			}
			if app.Retries < 0 {
				return usageErrorf("--retries must be >= 0")
			}
			return nil
		},
	}
	pf := root.PersistentFlags()
	pf.BoolVar(&app.JSON, "json", false, "emit machine-readable NDJSON (one object per line)")
	pf.StringVar(&app.Token, "token", "", "Crawlbase normal token (default $CRAWLBASE_TOKEN)")
	pf.StringVar(&app.JSToken, "js-token", "", "Crawlbase JavaScript token (default $CRAWLBASE_JS_TOKEN)")
	pf.DurationVar(&app.Timeout, "timeout", 90*time.Second, "per-request HTTP timeout")
	pf.IntVar(&app.Retries, "retries", 3, "max retries on retryable failures (429, 5xx, transient cb_status)")
	pf.BoolVar(&app.Debug, "debug", false, "verbose diagnostics on stderr (also $CRAWLCLIMB_DEBUG=1)")
	pf.BoolVarP(&app.Quiet, "quiet", "q", false, "suppress stderr summary lines (errors still shown)")

	root.AddCommand(
		newInstallCmd(app),
		newCrawlCmd(app),
		newMarkdownCmd(app),
		newScreenshotCmd(app),
		newStorageCmd(app),
		newSkillCmd(app),
		newVersionCmd(app),
	)
	return root
}

// Client returns the (lazily built, cached) API client.
func (app *App) Client() (Crawler, error) {
	if app.client != nil {
		return app.client, nil
	}
	factory := app.ClientFactory
	if factory == nil {
		factory = defaultClientFactory
	}
	c, err := factory(app)
	if err != nil {
		return nil, err
	}
	app.client = c
	return c, nil
}

func defaultClientFactory(app *App) (Crawler, error) {
	cfg := crawlbase.Config{
		Token:     app.Token,
		JSToken:   app.JSToken,
		Timeout:   app.Timeout,
		Retries:   app.Retries,
		UserAgent: "crawlclimb/" + app.Version,
	}
	// crawlbase.Config treats Retries==0 as "use the default"; the CLI's
	// --retries 0 must mean "never retry", which the client spells as -1.
	if app.Retries == 0 {
		cfg.Retries = -1
	}
	// Undocumented test hook: point the client at a stub Crawlbase server.
	if base := os.Getenv("CRAWLBASE_BASE_URL"); base != "" {
		cfg.BaseURL = base
	}
	if app.Debug {
		cfg.Logf = app.Logf
	}
	return crawlbase.New(cfg)
}

// interactive reports whether stdin is a terminal, so a command may
// prompt. Tests inject App.IsTerminal.
func (app *App) interactive() bool {
	if app.IsTerminal != nil {
		return app.IsTerminal()
	}
	f, ok := app.Stdin.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// lookPath returns the PATH lookup used for agent detection (nil means
// the package default, exec.LookPath).
func (app *App) lookPath() func(string) (string, error) {
	return app.LookPath
}

// Logf writes a debug line to stderr. Safe to use as crawlbase.Config.Logf.
func (app *App) Logf(format string, args ...any) {
	fmt.Fprintf(app.Stderr, "crawlclimb: debug: "+format+"\n", args...)
}

// Summaryf writes a one-line summary to stderr unless --quiet.
func (app *App) Summaryf(format string, args ...any) {
	if app.Quiet {
		return
	}
	fmt.Fprintf(app.Stderr, "crawlclimb: "+format+"\n", args...)
}

// Errorf writes an error line to stderr (never suppressed).
func (app *App) Errorf(format string, args ...any) {
	fmt.Fprintf(app.Stderr, "crawlclimb: error: "+format+"\n", args...)
}

func newVersionCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the crawlclimb version",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if app.JSON {
				return app.WriteJSON(map[string]any{"ok": true, "version": app.Version, "go": runtime.Version()})
			}
			fmt.Fprintf(app.Stdout, "crawlclimb %s (%s)\n", app.Version, runtime.Version())
			return nil
		},
	}
}

// ---- error classification ----

// exitError carries an explicit exit code.
type exitError struct {
	code   int
	err    error
	silent bool // already reported; Execute prints nothing more
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

// usageErrorf returns an error that maps to ExitUsage.
func usageErrorf(format string, args ...any) error {
	return &exitError{code: ExitUsage, err: fmt.Errorf(format, args...)}
}

// requestErrorf returns an error that maps to ExitRequest.
func requestErrorf(format string, args ...any) error {
	return &exitError{code: ExitRequest, err: fmt.Errorf(format, args...)}
}

// withCode wraps err so ExitCode(err) returns code.
func withCode(code int, err error) error {
	if err == nil {
		return nil
	}
	return &exitError{code: code, err: err}
}

// silentExit returns an error carrying code whose message has already been
// reported to the user; Execute will not print it again.
func silentExit(code int, err error) error {
	return &exitError{code: code, err: err, silent: true}
}

// ExitCode maps an error to a process exit code.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	if errors.Is(err, crawlbase.ErrNormalTokenRequired) ||
		errors.Is(err, crawlbase.ErrJSTokenRequired) ||
		errors.Is(err, crawlbase.ErrNoToken) {
		return ExitConfig
	}
	if errors.Is(err, crawlbase.ErrInvalidParams) {
		return ExitUsage
	}
	var apiErr *crawlbase.APIError
	if errors.As(err, &apiErr) {
		return ExitRequest
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ExitRequest
	}
	// cobra flag/arg parse errors arrive as plain errors before RunE.
	return ExitUsage
}
