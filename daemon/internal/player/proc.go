package player

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/loudness"
	"github.com/itsjaspermilan/picouch/daemon/internal/mpv"
)

// conn is the part of an mpv connection the player uses; tests replace it.
type conn interface {
	Command(ctx context.Context, args ...any) (json.RawMessage, error)
	Events() <-chan mpv.Event
	Done() <-chan struct{}
	Close() error
}

// Remote keys reach the daemon through mpv's own window when it has focus.
const inputConf = `UP repeatable script-message picouch-key up
DOWN repeatable script-message picouch-key down
LEFT repeatable script-message picouch-key left
RIGHT repeatable script-message picouch-key right
ENTER script-message picouch-key select
KP_ENTER script-message picouch-key select
MBTN_LEFT script-message picouch-key select
SPACE script-message picouch-key playpause
PLAYPAUSE script-message picouch-key playpause
PLAY script-message picouch-key playpause
PAUSE script-message picouch-key playpause
p script-message picouch-key playpause
ESC script-message picouch-key back
BS script-message picouch-key back
MBTN_RIGHT script-message picouch-key back
HOME script-message picouch-key home
h script-message picouch-key home
STOP script-message picouch-key stop
q script-message picouch-key stop
NEXT script-message picouch-key next
PREV script-message picouch-key previous
MENU script-message picouch-key menu
m script-message picouch-key menu
`

// launchMPV starts a long-lived, idle mpv and connects to its IPC socket.
func launchMPV(ctx context.Context, path, runtimeDir string, log *slog.Logger) (conn, error) {
	dir := filepath.Join(runtimeDir, "picouch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	inputPath := filepath.Join(dir, "mpv-input.conf")
	if err := os.WriteFile(inputPath, []byte(inputConf), 0o600); err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "mpv.sock")
	_ = os.Remove(socket)

	args := []string{
		"--no-config",
		"--idle=yes", "--force-window=no",
		"--input-ipc-server=" + socket,
		"--no-input-default-bindings", "--input-conf=" + inputPath,
		"--fullscreen", "--wayland-app-id=picouch-player", "--title=PiCouch",
		"--osc=no", "--osd-level=0", "--osd-bar=no", "--osd-on-seek=no",
		// The Pi's HEVC decoder outputs Broadcom's SAND layout, which Vulkan can't
		// import (a blank screen), and OpenGL under sway lands on the software
		// renderer. Copying the decoded frames back works and costs little CPU.
		"--keep-open=no", "--hwdec=drm-copy",
		"--cache=yes", "--demuxer-max-bytes=200MiB", "--demuxer-max-back-bytes=50MiB",
		"--network-timeout=30", "--hr-seek=yes",
		"--cursor-autohide=always", "--audio-display=no", "--ytdl=no",
		// When surround is mixed down to stereo, keep dialogue up front.
		"--audio-swresample-o=" + loudness.DialogueMix,
		"--sub-font=Inter", "--sub-bold=yes", "--sub-font-size=46",
		"--sub-border-size=2.5", "--sub-shadow-offset=1", "--sub-shadow-color=0/0.5",
		"--msg-level=all=warn",
	}
	if extra := "/etc/picouch/mpv.conf"; fileExists(extra) {
		args = append(args, "--include="+extra)
	}
	if fileExists(debugFlag) {
		if logFile, err := debugLogFile("mpv.log"); err == nil {
			args = append(args, "--log-file="+logFile)
		} else {
			log.Warn("no mpv debug log", "err", err)
		}
	}
	return startMPV(ctx, path, socket, args, log)
}

// launchMusicMPV starts a second, audio-only mpv for music. It never opens a
// window, so the shell stays on screen and keeps the remote while music plays.
func launchMusicMPV(ctx context.Context, path, runtimeDir string, log *slog.Logger) (conn, error) {
	dir := filepath.Join(runtimeDir, "picouch")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "mpv-music.sock")
	_ = os.Remove(socket)
	args := []string{
		"--no-config",
		"--idle=yes", "--force-window=no", "--video=no", "--audio-display=no",
		"--input-ipc-server=" + socket, "--no-input-default-bindings", "--input-terminal=no",
		"--audio-client-name=PiCouch Music",
		"--gapless-audio=weak", "--prefetch-playlist=yes",
		"--cache=yes", "--network-timeout=30", "--ytdl=no",
		"--msg-level=all=warn",
	}
	if fileExists(debugFlag) {
		if logFile, err := debugLogFile("mpv-music.log"); err == nil {
			args = append(args, "--log-file="+logFile)
		}
	}
	return startMPV(ctx, path, socket, args, log)
}

func startMPV(ctx context.Context, path, socket string, args []string, log *slog.Logger) (conn, error) {
	cmd := exec.Command(path, args...)
	cmd.Stdout = io.Discard
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start mpv: %w", err)
	}
	go logLines(stderr, log)
	exited := make(chan struct{})
	go func() {
		err := cmd.Wait()
		log.Info("mpv exited", "err", err)
		close(exited)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		dialCtx, cancel := context.WithTimeout(ctx, time.Second)
		c, err := mpv.Dial(dialCtx, socket)
		cancel()
		if err == nil {
			return &procConn{Client: c, cmd: cmd, exited: exited}, nil
		}
		select {
		case <-exited:
			return nil, errors.New("mpv exited during start-up")
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return nil, fmt.Errorf("mpv IPC socket did not appear: %w", err)
		}
	}
}

// procConn closes the mpv process along with the connection.
type procConn struct {
	*mpv.Client
	cmd    *exec.Cmd
	exited chan struct{}
}

func (p *procConn) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	_, _ = p.Client.Command(ctx, "quit")
	cancel()
	err := p.Client.Close()
	select {
	case <-p.exited:
	case <-time.After(2 * time.Second):
		_ = p.cmd.Process.Kill()
	}
	return err
}

func logLines(r io.Reader, log *slog.Logger) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			log.Warn("mpv", "msg", line)
		}
	}
}

// debugFlag turns on detailed logs: mpv's in ~/.local/state/picouch, sway's in the journal.
const debugFlag = "/etc/picouch/debug"

// debugLogFile returns where a new mpv writes its log, keeping the previous one.
func debugLogFile(name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".local", "state", "picouch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	_ = os.Rename(path, path+".1")
	return path, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
