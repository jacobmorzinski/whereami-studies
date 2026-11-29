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
			fmt.Fprintf(os.Stderr, "whereami: %s\nRun 'whereami --help' for usage.\n", ue.Msg)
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
