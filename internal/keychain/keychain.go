// Package keychain keeps secrets in the macOS keychain, where only their
// owner puts them and reads them: a provider's key, the token a remote
// service is spoken to with. Elsewhere there is no keychain, and nothing is
// found in it.
package keychain

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

// ErrNone is a keychain where there is none: not on a Mac.
var ErrNone = errors.New("no keychain here (it is the macOS keychain)")

// Get is the secret kept under service, and account where it is not empty,
// or "" when there is none.
func Get(service, account string) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	args := []string{"find-generic-password", "-s", service}
	if account != "" {
		args = append(args, "-a", account)
	}
	out, err := exec.Command("security", append(args, "-w")...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Set keeps secret under service and account, replacing what was there. The
// secret is handed to the keychain on its standard input, never on a
// command line, where every process could read it.
func Set(service, account, secret string) error {
	if runtime.GOOS != "darwin" {
		return ErrNone
	}
	if strings.ContainsAny(secret, "\n\r") {
		return errors.New("a secret is one line")
	}
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n",
		strconv.Quote(service), strconv.Quote(account), strconv.Quote(secret)))
	if out, err := cmd.CombinedOutput(); err != nil || strings.Contains(string(out), "rror") {
		return fmt.Errorf("the keychain would not keep %s: %v %s", service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Delete takes away what is kept under service and account; that there was
// nothing is no error.
func Delete(service, account string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	_ = exec.Command("security", "delete-generic-password", "-s", service, "-a", account).Run()
	return nil
}
