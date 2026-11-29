// whereami asks the operating system where you are.
package main

import (
	"errors"
	"fmt"
	"os"

	"whereami/internal/app"
	"whereami/internal/cli"
	"whereami/internal/platform"
)

func main() {
	req, err := cli.Parse(os.Args[1:])
	if err != nil {
		var ue *cli.UsageError
		if errors.As(err, &ue) {
			fmt.Fprint(os.Stderr, usageMessage(ue.Msg))
			os.Exit(2)
		}
		panic(err) // Parse only returns *UsageError
	}

	switch req.Mode {
	case cli.ModeHelp:
		fmt.Print(cli.Usage())
		return
	case cli.ModeVersion:
		fmt.Println(platform.Version)
		return
	}

	o := app.Run(req, platform.Native(), app.Timeout)
	fmt.Fprint(os.Stdout, o.Stdout)
	fmt.Fprint(os.Stderr, o.Stderr)
	os.Exit(o.Code)
}

// usageMessage is what a usage error prints on stderr, in the same
// "Error: …" form as the spec's runtime errors.
func usageMessage(msg string) string {
	return "Error: " + msg + "\nRun 'whereami --help' for usage.\n"
}
