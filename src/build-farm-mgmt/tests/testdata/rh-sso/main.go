// This test executable implements the rh-sso CLI contract without importing its
// module or contacting the real SSO service.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) != 4 || os.Args[2] != "--cookies" || os.Args[3] == "" {
		fmt.Fprintln(os.Stderr, "incorrect rh-sso arguments")
		return 2
	}
	verb, cookies := os.Args[1], os.Args[3]
	if expected := os.Getenv("RH_SSO_TEST_COOKIES"); expected != "" && cookies != expected {
		fmt.Fprintln(os.Stderr, "incorrect cookie file argument")
		return 2
	}
	calls, err := os.OpenFile(os.Getenv("RH_SSO_TEST_CALLS"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return 2
	}
	fmt.Fprintln(calls, verb)
	calls.Close()
	if os.Getenv("RH_SSO_TEST_WAIT") == verb {
		fmt.Fprintln(os.Stdout, "rh-sso waiting")
		time.Sleep(time.Minute)
	}
	switch verb {
	case "status":
		if data, _ := io.ReadAll(os.Stdin); len(data) != 0 {
			fmt.Fprintln(os.Stderr, "status received credentials intended for login")
			return 2
		}
		data, _ := os.ReadFile(cookies)
		code := 1
		if strings.Contains(string(data), "\tsso\tready") {
			code = 0
		}
		if value := os.Getenv("RH_SSO_TEST_STATUS"); value != "" {
			code, _ = strconv.Atoi(value)
		}
		if code == 0 && os.Getenv("RH_SSO_TEST_REWRITE_STATUS") != "" {
			if err := saveCookies(cookies); err != nil {
				return 2
			}
		}
		if code > 1 {
			fmt.Fprintln(os.Stderr, "rh-sso status unavailable")
			return code
		}
		fmt.Fprintf(os.Stdout, "{\"level\":\"info\",\"msg\":\"RH SSO authentication status\",\"authenticated\":%t}\n", code == 0)
		return code
	case "login":
		if value := os.Getenv("RH_SSO_TEST_LOGIN_EXIT"); value != "" && value != "0" {
			code, _ := strconv.Atoi(value)
			fmt.Fprintln(os.Stderr, "rh-sso login failed")
			return code
		}
		reader := bufio.NewReader(os.Stdin)
		fmt.Fprint(os.Stdout, "Kerberos ID: ")
		username, err := reader.ReadString('\n')
		if err != nil {
			return 2
		}
		fmt.Fprint(os.Stdout, "PIN + TOKEN: ")
		password, err := reader.ReadString('\n')
		if err != nil || strings.TrimSpace(username) != "user+name" || strings.TrimSpace(password) != "PIN&+TOKEN" {
			return 2
		}
		fmt.Fprintln(os.Stdout)
		if err := saveCookies(cookies); err != nil {
			return 2
		}
		fmt.Fprintln(os.Stdout, `{"level":"info","msg":"RH SSO authentication completed"}`)
		return 0
	default:
		return 2
	}
}

func saveCookies(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("# Netscape HTTP Cookie File\n#HttpOnly_.redhat.com\tTRUE\t/\tTRUE\t0\tsso\tready\n"), 0600)
}
