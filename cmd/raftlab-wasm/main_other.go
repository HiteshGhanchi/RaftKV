//go:build !(js && wasm)

// Command raftlab-wasm, built natively, speaks the same protocol as the
// browser build: one JSON request per line on stdin, one JSON response per
// line on stdout. With -parity it prints the reference lines that the
// WebAssembly build must reproduce exactly.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"raftlab/bridge"
)

func main() {
	parity := flag.Bool("parity", false, "print one line per run (seeds, then corpus repros) and exit")
	start := flag.Uint64("start", 1, "with -parity: first seed")
	seeds := flag.Int("seeds", 50, "with -parity: number of seeds")
	corpus := flag.String("corpus", "", "with -parity: also run every repro file in this directory")
	flag.Parse()

	if *parity {
		req := bridge.Request{Start: strconv.FormatUint(*start, 10), Count: *seeds}
		if *corpus != "" {
			rps, err := loadCorpus(*corpus)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			req.Repros = rps
		}
		lines, err := bridge.Parity(req)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, l := range lines {
			fmt.Println(l)
		}
		return
	}

	b := bridge.New()
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 64<<20)
	out := bufio.NewWriter(os.Stdout)
	for in.Scan() {
		out.Write(b.Handle(in.Bytes()))
		out.WriteByte('\n')
		out.Flush()
	}
	if err := in.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// loadCorpus reads the text of every repro in dir, in file-name order.
func loadCorpus(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		out = append(out, string(b))
	}
	return out, nil
}
