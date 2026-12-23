package prexec

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"sort"
)

const (
	ccppClangFormatCmd = "clang-format"
	ccppCpplintCmd     = "cpplint"
	ccppAptGetCmd      = "apt-get"
	ccppPip3Cmd        = "pip3"
	ccppInstallCmd     = "install"
	ccppDefaultStyle   = "file"
	ccppDefaultTarget  = "all"
	ccppFmtCommitMsg   = "style: clang-format"
)

var ccppExtensions = map[string]bool{
	".c":   true,
	".h":   true,
	".cpp": true,
	".hpp": true,
}

// CCppStepOptions configures C/C++ formatting, linting, and build subcommands.
type CCppStepOptions struct {
	RepoPath         string
	Dir              string
	BuildTarget      string
	ClangFormatStyle string
	SourceBranch     string
	RemoteURL        string
	Stdout           io.Writer
	Stderr           io.Writer
	Exec             ExecFunc
	Push             PushFunc
	LookPath         LookPathFunc
}

type ccppRunner struct {
	repoPath string
	stdout   io.Writer
	stderr   io.Writer
	execFn   ExecFunc
	lookPath LookPathFunc
}

func newCCppRunner(opts CCppStepOptions) ccppRunner {
	return ccppRunner{
		repoPath: resolveRepoPath(opts.RepoPath),
		stdout:   resolveWriter(opts.Stdout),
		stderr:   resolveWriter(opts.Stderr),
		execFn:   resolveExec(opts.Exec),
		lookPath: resolveLookPath(opts.LookPath),
	}
}

// RunFmtCCpp installs clang-format when needed, formats C/C++ sources, and pushes changes.
func RunFmtCCpp(ctx context.Context, opts CCppStepOptions) error {
	r := newCCppRunner(opts)
	files, err := collectCCppFiles(r.repoPath)
	if err != nil {
		return err
	}
	if len(files) > 0 {
		if err := r.ensureAptPackage(ctx, ccppClangFormatCmd, ccppClangFormatCmd); err != nil {
			return err
		}
		style := firstNonEmpty(opts.ClangFormatStyle, ccppDefaultStyle)
		args := append([]string{"--style=" + style, "-i"}, files...)
		if err := r.execFn(ctx, r.repoPath, nil, r.stdout, r.stderr, ccppClangFormatCmd, args...); err != nil {
			return err
		}
	}
	return pushFormattingIfConfigured(r.repoPath, ccppFmtCommitMsg, opts.SourceBranch, opts.RemoteURL, r.stdout, opts.Push)
}

// RunLintCCpp installs cpplint when needed and lints C/C++ sources under RepoPath.
func RunLintCCpp(ctx context.Context, opts CCppStepOptions) error {
	r := newCCppRunner(opts)
	files, err := collectCCppFiles(r.repoPath)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	if err := r.ensureCpplint(ctx); err != nil {
		return err
	}
	return r.execFn(ctx, r.repoPath, nil, r.stdout, r.stderr, ccppCpplintCmd, files...)
}

// RunBuildCCpp runs make BuildTarget inside Dir.
func RunBuildCCpp(ctx context.Context, opts CCppStepOptions) error {
	r := newCCppRunner(opts)
	workDir := filepath.Join(r.repoPath, firstNonEmpty(opts.Dir, "."))
	target := firstNonEmpty(opts.BuildTarget, ccppDefaultTarget)
	return r.execFn(ctx, workDir, nil, r.stdout, r.stderr, "make", target)
}

func (r ccppRunner) ensureAptPackage(ctx context.Context, tool, pkg string) error {
	if _, err := r.lookPath(tool); err == nil {
		return nil
	}
	if _, err := r.lookPath(ccppAptGetCmd); err != nil {
		return fmt.Errorf("%s is absent and %s is unavailable", tool, ccppAptGetCmd)
	}
	if err := r.execFn(ctx, r.repoPath, nil, r.stdout, r.stderr, ccppAptGetCmd, "update"); err != nil {
		return err
	}
	return r.execFn(ctx, r.repoPath, nil, r.stdout, r.stderr, ccppAptGetCmd, ccppInstallCmd, "-y", "--no-install-recommends", pkg)
}

func (r ccppRunner) ensureCpplint(ctx context.Context) error {
	if _, err := r.lookPath(ccppCpplintCmd); err == nil {
		return nil
	}
	if err := r.ensureAptPackage(ctx, ccppCpplintCmd, "python3-pip"); err != nil {
		return err
	}
	if err := r.execFn(ctx, r.repoPath, nil, r.stdout, r.stderr, ccppPip3Cmd, ccppInstallCmd, "--no-cache-dir", ccppCpplintCmd); err == nil {
		return nil
	}
	return r.execFn(ctx, r.repoPath, nil, r.stdout, r.stderr, ccppPip3Cmd, ccppInstallCmd, "--no-cache-dir", "--break-system-packages", ccppCpplintCmd)
}

func collectCCppFiles(repoPath string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(repoPath, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !ccppExtensions[filepath.Ext(d.Name())] {
			return nil
		}
		rel, err := filepath.Rel(repoPath, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}
