package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var tailscalePath = func() string {
	// Finder does not inherit the user's shell PATH.
	for _, p := range []string{"/usr/local/bin/tailscale", "/opt/homebrew/bin/tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale", "tailscale"} {
		if path, err := exec.LookPath(p); err == nil {
			return path
		}
	}
	return "tailscale"
}()

var ui sync.Mutex
var answers = make(chan string)

func display(n notice) bool {
	ui.Lock()
	defer ui.Unlock()
	if json.NewEncoder(os.Stdout).Encode(n) != nil {
		return false
	}
	select {
	case a := <-answers:
		return a == "ok"
	case <-time.After(5 * time.Second):
		os.Exit(1)
	}
	return false
}

func startReceiver(terminal bool) (func(notice) bool, error) {
	if terminal {
		return nil, errors.New("use Teleopen.app on macOS")
	}
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			command, id, ok := strings.Cut(sc.Text(), " ")
			if !ok {
				answers <- command
				continue
			}
			resolve(id, command)
		}
		os.Exit(0)
	}()
	fmt.Println("ready")
	return display, nil
}
