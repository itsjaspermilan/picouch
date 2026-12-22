package player

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"
)

var diagProps = []string{
	"current-gpu-context", "hwdec-current", "video-params", "dwidth", "dheight",
	"display-names", "display-fps", "window-minimized", "focused", "fullscreen",
	"estimated-vf-fps", "frame-drop-count", "vo-delayed-frame-count", "time-pos",
}

// videoDiagnostics describes mpv's video output, for chasing pictures that never appear.
func (p *Player) videoDiagnostics(ctx context.Context, c conn) string {
	var b strings.Builder
	for _, name := range diagProps {
		res, err := c.Command(ctx, "get_property", name)
		if err != nil {
			fmt.Fprintf(&b, "%s=<%v> ", name, err)
			continue
		}
		fmt.Fprintf(&b, "%s=%s ", name, res)
	}
	return strings.TrimSpace(b.String())
}

// logSwayTree logs every window as sway sees it.
func logSwayTree(log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "swaymsg", "-r", "-t", "get_tree").Output()
	if err != nil {
		log.Warn("sway tree", "err", err)
		return
	}
	type node struct {
		Type           string          `json:"type"`
		Name           string          `json:"name"`
		AppID          string          `json:"app_id"`
		Visible        *bool           `json:"visible"`
		Focused        bool            `json:"focused"`
		FullscreenMode int             `json:"fullscreen_mode"`
		PID            int             `json:"pid"`
		Rect           json.RawMessage `json:"rect"`
		Nodes          []node          `json:"nodes"`
		Floating       []node          `json:"floating_nodes"`
	}
	var root node
	if err := json.Unmarshal(out, &root); err != nil {
		log.Warn("sway tree", "err", err)
		return
	}
	var walk func(n node, path string)
	walk = func(n node, path string) {
		path += "/" + n.Name
		if n.Type == "con" || n.Type == "floating_con" {
			vis := n.Visible != nil && *n.Visible
			log.Warn("sway window", "path", path, "app", n.AppID, "pid", n.PID, "visible", vis,
				"focused", n.Focused, "fullscreen", n.FullscreenMode, "rect", string(n.Rect))
		}
		for _, c := range append(n.Nodes, n.Floating...) {
			walk(c, path)
		}
	}
	walk(root, "")
}
