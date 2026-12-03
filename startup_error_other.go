//go:build !windows

package main

import (
	"fmt"
	"os"
)

func reportStartupError(err error) {
	if err == nil {
		return
	}
	_, message, _ := formatStartupErrorDialog(err)
	fmt.Fprintf(os.Stderr, "%s\n", message)
}
