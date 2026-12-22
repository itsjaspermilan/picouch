package youtube

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/itsjaspermilan/picouch/daemon/internal/cdp"
)

type chromium struct {
	*cdp.Conn
	cmd  *exec.Cmd
	done chan struct{}
}

func launchChromium(path, dir string) (browser, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Chromium reads commands from fd 3 and writes replies to fd 4.
	cmdR, cmdW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	resR, resW, err := os.Pipe()
	if err != nil {
		cmdR.Close()
		cmdW.Close()
		return nil, err
	}
	cmd := exec.Command(path,
		"--remote-debugging-pipe",
		"--ozone-platform=wayland",
		"--class="+AppID,
		"--kiosk",
		"--user-data-dir="+dir,
		"--user-agent="+userAgent,
		"--no-first-run", "--noerrdialogs", "--disable-infobars", "--disable-session-crashed-bubble",
		"--disable-features=Translate,MediaRouter",
		"--autoplay-policy=no-user-gesture-required",
		"--password-store=basic", "--check-for-update-interval=31536000",
		"about:blank",
	)
	cmd.ExtraFiles = []*os.File{cmdR, resW}
	// Own process group, so a forced stop takes Chromium's helper processes along.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	cmdR.Close()
	resW.Close()
	if err != nil {
		cmdW.Close()
		resR.Close()
		return nil, err
	}
	c := &chromium{Conn: cdp.New(resR, cmdW), cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		cmdW.Close()
		resR.Close()
		close(c.done)
	}()
	return c, nil
}

func (c *chromium) Done() <-chan struct{} { return c.done }

// Close asks Chromium to quit, which saves cookies (the sign-in), and kills it if it hangs.
func (c *chromium) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = c.Call(ctx, "", "Browser.close", nil, nil)
	cancel()
	select {
	case <-c.done:
		return
	case <-time.After(5 * time.Second):
	}
	_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
	<-c.done
}

// Sway switches workspaces with swaymsg (SWAYSOCK comes from the session environment).
type Sway struct{}

func (Sway) ShowWorkspace(name string) error {
	return exec.Command("swaymsg", "-q", "workspace", name).Run()
}
