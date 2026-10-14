//go:build darwin || linux || freebsd || openbsd || netbsd

package probe

import (
	"context"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

type Options struct {
	Duration time.Duration
	Enhanced bool
	Expected string
}
type Result struct {
	Events      []Event
	Environment string
	Enhanced    bool
	Expected    string
	Truncated   bool
}

func display(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(s))
}
func Environment() string {
	var parts []string
	for _, name := range []string{"TERM_PROGRAM", "TERM", "TMUX_PANE", "HERDR_PANE_ID", "HERDR_WORKSPACE_ID", "NVIM"} {
		if value := os.Getenv(name); value != "" {
			parts = append(parts, name+"="+value)
		}
	}
	return strings.Join(parts, "  ")
}
func Capture(ctx context.Context, tty *os.File, out io.Writer, opts Options) (result Result, err error) {
	result.Environment = Environment()
	result.Enhanced = opts.Enhanced
	result.Expected = opts.Expected
	state, err := term.MakeRaw(tty.Fd())
	if err != nil {
		return result, err
	}
	defer func() {
		if restore := term.Restore(tty.Fd(), state); err == nil {
			err = restore
		}
	}()
	if opts.Enhanced {
		if _, err = io.WriteString(out, "\x1b[>1u"); err != nil {
			return result, err
		}
		defer io.WriteString(out, "\x1b[<u")
	}
	mode := "baseline (no new keyboard reporting request)"
	if opts.Enhanced {
		mode = "enhanced reporting requested; support is not assumed"
	}
	fmt.Fprintf(out, "negokeyator key tester — %s\r\nActual terminal: %s\r\n", mode, display(result.Environment))
	if opts.Expected != "" {
		fmt.Fprintf(out, "Selected binding (prediction only): %s\r\n", display(opts.Expected))
	}
	fmt.Fprintf(out, "Capture window: %.0fs. Outer shortcuts remain active; this app does not synthesize keys.\r\n", opts.Duration.Seconds())
	if opts.Duration <= 0 {
		opts.Duration = 10 * time.Second
	}
	end := time.Now().Add(opts.Duration)
	var pending []byte
	var last time.Time
	flush := func() {
		if len(pending) == 0 {
			return
		}
		for _, event := range Decode(pending) {
			if len(result.Events) >= 256 {
				result.Truncated = true
				break
			}
			result.Events = append(result.Events, event)
			fmt.Fprintf(out, "%-28s bytes=%s  %s\r\n", display(event.Key), event.Hex, event.Protocol)
		}
		pending = nil
	}
	data := make([]byte, 4096)
	for time.Now().Before(end) {
		if ctx.Err() != nil {
			flush()
			return result, ctx.Err()
		}
		// Darwin rejects poll on /dev/tty; select works for the controlling terminal.
		var ready unix.FdSet
		fd := int(tty.Fd())
		if fd >= unix.NFDBITS*len(ready.Bits) {
			return result, fmt.Errorf("terminal descriptor exceeds select capacity")
		}
		ready.Set(fd)
		timeout := unix.NsecToTimeval(int64(20 * time.Millisecond))
		n, e := unix.Select(fd+1, &ready, nil, nil, &timeout)
		if e != nil && e != unix.EINTR {
			return result, e
		}
		if n > 0 && ready.IsSet(fd) {
			count, e := unix.Read(int(tty.Fd()), data)
			if e != nil {
				return result, e
			}
			if count == 0 {
				select {
				case <-ctx.Done():
					return result, ctx.Err()
				case <-time.After(20 * time.Millisecond):
				}
				continue
			}
			if len(pending)+count > 16384 {
				flush()
				result.Truncated = true
			}
			pending = append(pending, data[:count]...)
			last = time.Now()
		}
		if len(pending) > 0 && time.Since(last) > 45*time.Millisecond {
			flush()
		}
		if result.Truncated {
			break
		}
	}
	flush()
	if len(result.Events) == 0 {
		fmt.Fprint(out, "No event received. An upstream capture is possible; its owner is not proven.\r\n")
	}
	fmt.Fprint(out, "Capture complete. Terminal state restored on return.\r\n")
	return result, nil
}
func Open(ctx context.Context, out io.Writer, opts Options) (Result, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return Result{}, err
	}
	defer tty.Close()
	return Capture(ctx, tty, out, opts)
}
