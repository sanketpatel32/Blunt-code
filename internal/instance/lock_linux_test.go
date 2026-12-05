//go:build linux

package instance

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestAcquirePreventsSecondBackendForSameDataDir(t *testing.T) {
	dir := t.TempDir()
	first, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := Acquire(dir); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second acquire error = %v, want ErrAlreadyRunning", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Acquire(dir)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	defer second.Close()
}

func TestAcquireCompetingProcess(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHelperProcess$")
	cmd.Env = append(os.Environ(), "BLUNTCODE_LOCK_HELPER=1", "BLUNTCODE_LOCK_DIR="+dir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	waited := false
	defer func() {
		_ = cmd.Process.Kill()
		if !waited {
			<-waitDone
		}
	}()

	ready := make(chan error, 1)
	go func() {
		_, err := bufio.NewReader(stdout).ReadString('\n')
		ready <- err
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("helper did not report readiness: %v; stderr %q", err, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("helper timed out before readiness; stderr %q", stderr.String())
	}

	if guard, err := Acquire(dir); !errors.Is(err, ErrAlreadyRunning) {
		if guard != nil {
			_ = guard.Close()
		}
		t.Fatalf("acquire while helper holds lock error = %v, want ErrAlreadyRunning", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-waitDone:
		waited = true
	case <-time.After(5 * time.Second):
		t.Fatal("helper did not exit after kill")
	}
	guard, err := Acquire(dir)
	if err != nil {
		t.Fatalf("acquire after competing process exit: %v", err)
	}
	defer guard.Close()
}

func TestLockHelperProcess(t *testing.T) {
	if os.Getenv("BLUNTCODE_LOCK_HELPER") != "1" {
		return
	}
	guard, err := Acquire(os.Getenv("BLUNTCODE_LOCK_DIR"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer guard.Close()
	fmt.Println("ready")
	time.Sleep(time.Hour)
}
