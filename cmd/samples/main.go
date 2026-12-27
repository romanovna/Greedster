// Command samples writes made-up bank statements and CSV files for trying imports by hand (task samples).
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"greedster/internal/samples"
)

func main() {
	out := flag.String("out", "dist/samples", "directory to write the files into")
	flag.Parse()
	files := samples.Files(time.Now())
	for name, data := range files {
		path := filepath.Join(*out, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("%d files in %s, see %s\n", len(files), *out, filepath.Join(*out, "README.md"))
}
