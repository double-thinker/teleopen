package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/term"
)

const tailscalePath = "tailscale"
const notifyService = "org.freedesktop.Notifications"
const notifyPath dbus.ObjectPath = "/org/freedesktop/Notifications"

func startReceiver(terminal bool) (func(notice) bool, error) {
	if terminal || (os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "") {
		if !terminal && !term.IsTerminal(0) {
			return nil, errors.New("no graphical session. Run teleopen receive --terminal in an interactive shell")
		}
		return startTerminal(), nil
	}
	return startDesktop()
}

func summary(n notice) string {
	u, _ := url.Parse(n.URL)
	text := u.Host
	if n.Warning != "" {
		return n.Warning + " · " + text
	}
	if n.Port != 0 {
		text += fmt.Sprintf(" · Callback %d", n.Port)
	}
	return text
}

func startTerminal() func(notice) bool {
	var mu sync.Mutex
	links := map[int]notice{}
	next := 0
	fmt.Fprintln(os.Stderr, "Teleopen receiver ready. Use show ID or ignore ID. Shown URLs may contain secrets.")
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var cmd string
			var id int
			if _, err := fmt.Sscan(sc.Text(), &cmd, &id); err != nil || (cmd != "show" && cmd != "ignore") {
				fmt.Fprintln(os.Stderr, "Use show ID or ignore ID.")
				continue
			}
			mu.Lock()
			n, ok := links[id]
			delete(links, id)
			mu.Unlock()
			if !ok {
				fmt.Fprintln(os.Stderr, "Unknown or expired link.")
				continue
			}
			if cmd == "show" {
				resolve(n.ID, "go")
				fmt.Println(n.URL)
			} else {
				resolve(n.ID, "stop")
			}
		}
		os.Exit(0)
	}()
	return func(n notice) bool {
		mu.Lock()
		defer mu.Unlock()
		if len(links) >= 12 {
			return false
		}
		next++
		id := next
		links[id] = n
		fmt.Fprintf(os.Stderr, "[%d] %q · %s\n", id, n.Sender, summary(n))
		time.AfterFunc(10*time.Minute, func() { mu.Lock(); delete(links, id); mu.Unlock(); resolve(n.ID, "stop") })
		return true
	}
}

type desktopLink struct {
	notice
	timer *time.Timer
}
type desktop struct {
	mu    sync.Mutex
	links map[uint32]desktopLink
	obj   dbus.BusObject
}

func startDesktop() (func(notice) bool, error) {
	conn, e := dbus.ConnectSessionBus()
	if e != nil {
		return nil, e
	}
	d := &desktop{links: make(map[uint32]desktopLink), obj: conn.Object(notifyService, notifyPath)}
	var caps []string
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if e = d.obj.CallWithContext(ctx, notifyService+".GetCapabilities", 0).Store(&caps); e != nil {
		return nil, fmt.Errorf("desktop notifications unavailable. Try teleopen receive --terminal: %w", e)
	}
	actions := false
	for _, c := range caps {
		if c == "actions" {
			actions = true
		}
	}
	if !actions {
		return nil, errors.New("notification server lacks action buttons. Use teleopen receive --terminal")
	}
	signals := make(chan *dbus.Signal, 64)
	conn.Signal(signals)
	if e = conn.AddMatchSignal(dbus.WithMatchSender(notifyService), dbus.WithMatchInterface(notifyService), dbus.WithMatchObjectPath(notifyPath)); e != nil {
		return nil, e
	}
	go func() {
		for s := range signals {
			if s == nil || len(s.Body) != 2 {
				continue
			}
			id, ok := s.Body[0].(uint32)
			if !ok {
				continue
			}
			switch s.Name {
			case notifyService + ".ActionInvoked":
				action, _ := s.Body[1].(string)
				d.finish(id, action, "")
			case notifyService + ".NotificationClosed":
				d.finish(id, "closed", "")
			}
		}
		os.Exit(1)
	}()
	fmt.Fprintln(os.Stderr, "Teleopen desktop receiver ready.")
	return d.display, nil
}

func (d *desktop) display(n notice) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.links) >= 12 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	buttons := []string{"open", "Open", "copy", "Copy", "ignore", "Ignore"}
	var id uint32
	err := d.obj.CallWithContext(ctx, notifyService+".Notify", 0, "Teleopen", uint32(0), "web-browser", n.Sender+" · Link received", html.EscapeString(summary(n)), buttons, map[string]dbus.Variant{}, int32(600000)).Store(&id)
	if err != nil {
		return false
	}
	if old, ok := d.links[id]; ok {
		old.timer.Stop()
		resolve(old.ID, "stop")
	}
	d.links[id] = desktopLink{n, time.AfterFunc(10*time.Minute, func() { d.finish(id, "expire", n.ID) })}
	return true
}
func (d *desktop) finish(id uint32, action, expected string) {
	d.mu.Lock()
	link, ok := d.links[id]
	if !ok || (expected != "" && link.ID != expected) {
		d.mu.Unlock()
		return
	}
	delete(d.links, id)
	link.timer.Stop()
	d.mu.Unlock()
	if action != "closed" {
		d.obj.Call(notifyService+".CloseNotification", dbus.FlagNoReplyExpected, id)
	}
	if action != "copy" && action != "open" {
		resolve(link.ID, "stop")
		return
	}
	go func() {
		cmd, e := desktopCommand(action, link.URL)
		if e == nil {
			e = cmd.Start()
		}
		if e != nil {
			resolve(link.ID, "stop")
			fmt.Fprintln(os.Stderr, "Teleopen:", e)
			return
		}
		resolve(link.ID, "go")
		if cmd.Wait() != nil {
			fmt.Fprintln(os.Stderr, "Teleopen: desktop action failed")
		}
	}()
}
func desktopCommand(action, raw string) (*exec.Cmd, error) {
	if action == "open" {
		cmd := exec.Command("xdg-open", raw)
		cmd.Env = []string{}
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "BROWSER=") {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		return cmd, nil
	}
	if action != "copy" {
		return nil, errors.New("unknown action")
	}
	var cmd *exec.Cmd
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, e := exec.LookPath("wl-copy"); e == nil {
			cmd = exec.Command("wl-copy")
		}
	}
	if cmd == nil && os.Getenv("DISPLAY") != "" {
		if _, e := exec.LookPath("xclip"); e == nil {
			cmd = exec.Command("xclip", "-selection", "clipboard")
		} else if _, e := exec.LookPath("xsel"); e == nil {
			cmd = exec.Command("xsel", "--clipboard", "--input")
		}
	}
	if cmd == nil {
		return nil, errors.New("install wl-copy, xclip, or xsel for clipboard support")
	}
	cmd.Stdin = strings.NewReader(raw)
	return cmd, nil
}
