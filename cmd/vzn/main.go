// Command vzn runs the shell in your own terminal, for development.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/sarbojitrana/project-view/projects"
	"github.com/sarbojitrana/vzn/content"
	"github.com/sarbojitrana/vzn/internal/apps"
	"github.com/sarbojitrana/vzn/internal/shell"
	"github.com/sarbojitrana/vzn/internal/vfs"
)

func main() {
	defaultConfig, err := projects.ConfigPath()
	if err != nil {
		log.Fatal(err)
	}
	line := flag.String("c", "", "run one line and exit")
	projectConfig := flag.String("projects", defaultConfig, "project-view's config.json")
	flag.Parse()

	tree, err := vfs.Load(content.FS(), time.Now())
	if err != nil {
		log.Fatal(err)
	}
	s := shell.NewSession(tree)
	s.Terminal = isTerminal(os.Stdout)
	s.Apps = map[string]shell.App{
		"project-view": apps.ProjectView(*projectConfig, &projects.Client{}),
	}
	ctx := context.Background()

	if *line != "" {
		os.Exit(s.Exec(ctx, *line, os.Stdout, os.Stderr))
	}

	interactive := isTerminal(os.Stdin)
	if interactive {
		if motd, err := s.FS.ReadFile("/etc/motd"); err == nil {
			fmt.Printf("%s\n", motd)
		}
	}
	in := bufio.NewScanner(os.Stdin)
	status := 0
	for !s.Exited {
		if interactive {
			fmt.Print(s.Prompt())
		}
		if !in.Scan() {
			break
		}
		status = s.Exec(ctx, in.Text(), os.Stdout, os.Stderr)
	}
	if err := in.Err(); err != nil {
		log.Fatal(err)
	}
	os.Exit(status)
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
