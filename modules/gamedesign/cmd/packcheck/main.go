// Command packcheck emits detached study candidates or checks a portable copy.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/hollis-labs/studio/internal/gamedesign"
	"os"
	"strconv"
)

func run() error {
	var value any
	var err error
	switch {
	case len(os.Args) == 3 && os.Args[1] == "--generate":
		seed, e := strconv.ParseUint(os.Args[2], 10, 32)
		if e != nil {
			return e
		}
		value, err = gamedesign.Generate(uint32(seed))
	case len(os.Args) == 2:
		f, e := os.Open(os.Args[1])
		if e != nil {
			return e
		}
		defer f.Close()
		value, err = gamedesign.Validate(f)
	default:
		return fmt.Errorf("usage: packcheck FILE | packcheck --generate SEED")
	}
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
