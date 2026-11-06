package sso

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// CredentialPrompt reads a Kerberos ID and PIN + TOKEN from input. Password
// input is hidden on a terminal; piped input is read as two lines per attempt.
func CredentialPrompt(input io.Reader, output io.Writer) Prompt {
	reader := bufio.NewReader(input)
	readLine := func() (string, error) {
		line, err := reader.ReadString('\n')
		if errors.Is(err, io.EOF) && len(line) > 0 {
			err = nil
		}
		return strings.TrimRight(line, "\r\n"), err
	}
	return func() (string, string, error) {
		if _, err := fmt.Fprint(output, "Kerberos ID: "); err != nil {
			return "", "", err
		}
		username, err := readLine()
		if err != nil {
			return "", "", err
		}
		if _, err := fmt.Fprint(output, "PIN + TOKEN: "); err != nil {
			return "", "", err
		}
		var password string
		if file, ok := input.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
			var data []byte
			data, err = term.ReadPassword(int(file.Fd()))
			password = string(data)
		} else {
			password, err = readLine()
		}
		if err != nil {
			return "", "", err
		}
		if _, err := fmt.Fprintln(output); err != nil {
			return "", "", err
		}
		return username, password, nil
	}
}
