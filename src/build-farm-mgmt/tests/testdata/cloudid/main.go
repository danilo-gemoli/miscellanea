// This executable stands in for oc/kubectl, validating cloudid arguments and
// returning per-context responses without contacting real clusters.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	data, err := os.ReadFile(os.Getenv("TP_TEST_CLOUDID_FIXTURE"))
	if err != nil {
		fail(err)
	}
	var fixture struct {
		Kubeconfig string
		CLI        string
		Responses  map[string]struct {
			Stdout, Stderr string
			ExitCode       int
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		fail(err)
	}
	args := os.Args[1:]
	if len(args) != 5 || args[0] != "cloudid" || args[1] != "--kubeconfig" || args[2] != fixture.Kubeconfig || args[3] != "--context" {
		fail(fmt.Errorf("unexpected arguments: %q", args))
	}
	if filepath.Base(os.Args[0]) != fixture.CLI {
		fail(fmt.Errorf("unexpected CLI: %s", os.Args[0]))
	}
	response, ok := fixture.Responses[args[4]]
	if !ok {
		fail(fmt.Errorf("unexpected context: %s", args[4]))
	}
	fmt.Fprint(os.Stdout, response.Stdout)
	fmt.Fprint(os.Stderr, response.Stderr)
	os.Exit(response.ExitCode)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}
