package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sort"

	"github.com/roie/frigo/internal/frigo"
	gitpkg "github.com/roie/frigo/internal/git"
	"github.com/roie/frigo/internal/registry"
	"github.com/roie/frigo/internal/repository"
)

var minimumGitVersion = gitpkg.Version{Major: 2, Minor: 23, Patch: 0}

var version = "dev"

func resolvedVersion() string {
	moduleVersion := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		moduleVersion = info.Main.Version
	}
	return selectVersion(version, moduleVersion)
}

func selectVersion(linkerVersion, moduleVersion string) string {
	if linkerVersion != "dev" {
		return linkerVersion
	}
	if len(moduleVersion) > 1 && moduleVersion[0] == 'v' && moduleVersion[1] >= '0' && moduleVersion[1] <= '9' {
		return moduleVersion[1:]
	}
	return "dev"
}

// Run executes the frigo command using the process working directory.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "frigo: determine current directory: %v\n", err)
		return 1
	}
	return runAt(ctx, args, stdin, stdout, stderr, cwd, gitpkg.Client{Path: "git"})
}

func runAt(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, cwd string, client gitpkg.Client) int {
	_ = stdin
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	if args[0] == "help" {
		if len(args) == 1 {
			printHelp(stdout)
			return 0
		}
		return printUsageError(stderr, &usageError{message: "help does not accept arguments", general: true})
	}
	if args[0] == "--help" {
		if len(args) == 1 {
			printHelp(stdout)
			return 0
		}
		return printUsageError(stderr, &usageError{message: "--help does not accept arguments", general: true})
	}
	if args[0] == "--version" {
		if len(args) == 1 {
			fmt.Fprintf(stdout, "frigo %s\n", resolvedVersion())
			return 0
		}
		return printUsageError(stderr, &usageError{message: "--version does not accept arguments", general: true})
	}

	parsed, usageErr := parseArgs(args)
	if usageErr != nil {
		return printUsageError(stderr, usageErr)
	}

	if err := gitpkg.CheckMinimum(ctx, client, minimumGitVersion); err != nil {
		return printError(stderr, err)
	}
	repo, err := repository.Discover(ctx, client, cwd)
	if err != nil {
		return printError(stderr, err)
	}
	workspace := frigo.NewWorkspace(repo, client, cwd)

	switch parsed.name {
	case "add":
		result, err := workspace.Add(ctx, parsed.paths)
		if err != nil {
			return printError(stderr, err)
		}
		for _, path := range result.Added {
			fmt.Fprintf(stdout, "added %s\n", path)
		}
		alreadyOwned := make([]string, 0, len(result.AlreadyOwned))
		for path := range result.AlreadyOwned {
			alreadyOwned = append(alreadyOwned, path)
		}
		sort.Strings(alreadyOwned)
		for _, path := range alreadyOwned {
			covering := result.AlreadyOwned[path]
			if covering == path {
				fmt.Fprintf(stdout, "already owned %s\n", path)
			} else {
				fmt.Fprintf(stdout, "already owned %s via %s\n", path, covering)
			}
		}
	case "release":
		var result registry.ReleaseResult
		var err error
		if parsed.all {
			result, err = workspace.ReleaseAll(ctx, parsed.force)
		} else {
			result, err = workspace.Release(ctx, parsed.paths, parsed.force)
		}
		if err != nil {
			return printError(stderr, err)
		}
		for _, path := range result.Released {
			fmt.Fprintf(stdout, "released %s\n", path)
		}
	case "status":
		if parsed.output == outputPorcelainV1 {
			output, err := workspace.StatusPorcelain(ctx, parsed.paths)
			if err != nil {
				return printError(stderr, err)
			}
			return writeMachineOutput(stdout, stderr, output)
		}
		status, err := workspace.StatusSnapshot(ctx)
		if err != nil {
			return printError(stderr, err)
		}
		fmt.Fprintln(stdout, "main")
		printIndentedStatus(stdout, status.Main)
		fmt.Fprintln(stdout, "frigo")
		printIndentedStatus(stdout, status.Frigo)
	case "list", "ls":
		paths, err := workspace.List(ctx, nil)
		if err != nil {
			return printError(stderr, err)
		}
		if parsed.output == outputNUL {
			sort.Strings(paths)
			output := make([]byte, 0)
			for _, path := range paths {
				output = append(output, path...)
				output = append(output, 0)
			}
			return writeMachineOutput(stdout, stderr, output)
		}
		for _, path := range paths {
			fmt.Fprintln(stdout, path)
		}
	case "diff":
		if parsed.output == outputPatch {
			output, err := workspace.DiffPatch(ctx, parsed.paths)
			if err != nil {
				return printError(stderr, err)
			}
			return writeMachineOutput(stdout, stderr, output)
		}
		output, err := workspace.Diff(ctx, parsed.paths)
		if err != nil {
			return printError(stderr, err)
		}
		if output == "" {
			fmt.Fprintln(stdout, "no changes")
		} else {
			fmt.Fprintln(stdout, output)
		}
	case "commit":
		result, err := workspace.Commit(ctx, frigo.CommitOptions{
			Message: parsed.message,
			All:     parsed.all,
			Paths:   parsed.paths,
		})
		if err != nil {
			return printError(stderr, err)
		}
		if !result.Committed {
			fmt.Fprintln(stdout, "nothing to commit")
		} else {
			fmt.Fprintf(stdout, "committed %s\n", result.Commit)
		}
	case "log":
		if parsed.output == outputPorcelainV1 {
			output, err := workspace.LogPorcelain(ctx, frigo.LogOptions{
				Revision: parsed.revision,
				MaxCount: parsed.maxCount,
				Skip:     parsed.skip,
			})
			if err != nil {
				return printError(stderr, err)
			}
			return writeMachineOutput(stdout, stderr, output)
		}
		output, err := workspace.Log(ctx)
		if err != nil {
			return printError(stderr, err)
		}
		fmt.Fprintln(stdout, output)
	case "show":
		switch parsed.output {
		case outputNameStatus:
			output, err := workspace.ShowNameStatus(ctx, parsed.revision, parsed.paths)
			if err != nil {
				return printError(stderr, err)
			}
			return writeMachineOutput(stdout, stderr, output)
		case outputPatch:
			output, err := workspace.ShowPatch(ctx, parsed.revision, parsed.paths)
			if err != nil {
				return printError(stderr, err)
			}
			return writeMachineOutput(stdout, stderr, output)
		case outputBlob:
			output, err := workspace.ShowBlob(ctx, parsed.revision, parsed.blobPath)
			if err != nil {
				return printError(stderr, err)
			}
			return writeMachineOutput(stdout, stderr, output)
		}
		output, err := workspace.Show(ctx, parsed.revision, parsed.paths)
		if err != nil {
			return printError(stderr, err)
		}
		fmt.Fprintln(stdout, output)
	case "restore":
		paths, err := workspace.Restore(ctx, parsed.paths)
		if err != nil {
			return printError(stderr, err)
		}
		for _, path := range paths {
			fmt.Fprintf(stdout, "restored %s\n", path)
		}
	case "locate":
		path, initialized, err := workspace.Locate(ctx)
		if err != nil {
			return printError(stderr, err)
		}
		if parsed.output == outputPorcelainV1 {
			if !initialized {
				return 0
			}
			return writeMachineOutput(stdout, stderr, append([]byte(path), 0))
		}
		if !initialized {
			fmt.Fprintln(stdout, "not initialized")
		} else {
			fmt.Fprintln(stdout, path)
		}
	case "doctor":
		result, err := workspace.DoctorWithPlan(ctx, frigo.DoctorOptions{Repair: parsed.repair}, func(actions []frigo.DoctorAction) error {
			for _, action := range actions {
				if _, err := fmt.Fprintf(stdout, "plan %s %q: %s\n", action.Code, action.Path, action.Description); err != nil {
					return fmt.Errorf("print complete doctor repair plan: %w", err)
				}
			}
			return nil
		})
		for _, action := range result.Applied {
			fmt.Fprintf(stdout, "applied %s %q: %s\n", action.Code, action.Path, action.Description)
		}
		if err != nil {
			return printError(stderr, err)
		}
		if len(result.Issues) == 0 {
			fmt.Fprintln(stdout, "ok")
			return 0
		}
		for _, issue := range result.Issues {
			fmt.Fprintf(stdout, "issue %s %q: %s\n", issue.Code, issue.Path, issue.Message)
		}
		return 1
	}
	return 0
}

func printUsageError(stderr io.Writer, err *usageError) int {
	fmt.Fprintf(stderr, "frigo: %s\n", err.message)
	fmt.Fprintln(stderr)
	if err.general {
		printUsage(stderr)
	} else {
		printCommandUsage(stderr, err.command)
	}
	return 2
}

func printError(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "frigo: %v\n", err)
	return 1
}

func writeMachineOutput(stdout, stderr io.Writer, output []byte) int {
	if len(output) == 0 {
		return 0
	}
	written, err := stdout.Write(output)
	if err != nil {
		return printError(stderr, fmt.Errorf("write machine output: %w", err))
	}
	if written != len(output) {
		return printError(stderr, fmt.Errorf("write machine output: %w", io.ErrShortWrite))
	}
	return 0
}
