package cli

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fatih/color"
	"github.com/subbeh/statemate/internal/util"
)

// repoURL is a repository named on the command line.
type repoURL struct {
	// remote is the origin the clone should end up with.
	remote string
	// bootstrap is the HTTPS URL to clone from before any credentials exist,
	// or empty when there is none.
	bootstrap string
}

var (
	shorthandRepo = regexp.MustCompile(`^([A-Za-z0-9][\w.-]*)(?:/([\w.-]+))?$`)
	scpRepo       = regexp.MustCompile(`^(?:[\w.-]+@)?([A-Za-z0-9][\w.-]*):(.+)$`)
)

func parseRepo(arg string, ssh bool) (repoURL, error) {
	if m := shorthandRepo.FindStringSubmatch(arg); m != nil && arg != "." && arg != ".." {
		name := strings.TrimSuffix(m[2], ".git")
		if name == "" {
			name = "dotfiles"
		}
		r := repoURL{bootstrap: fmt.Sprintf("https://github.com/%s/%s.git", m[1], name)}
		r.remote = r.bootstrap
		if ssh {
			r.remote = fmt.Sprintf("git@github.com:%s/%s.git", m[1], name)
		}
		return r, nil
	}
	if ssh {
		return repoURL{}, fmt.Errorf("--ssh only applies to the user[/repo] shorthand")
	}

	if scheme, _, ok := strings.Cut(arg, "://"); ok {
		switch scheme {
		case "https", "http":
			return repoURL{remote: arg, bootstrap: arg}, nil
		case "ssh":
			u, err := url.Parse(arg)
			if err != nil {
				return repoURL{}, fmt.Errorf("parsing repository URL: %w", err)
			}
			return repoURL{remote: arg, bootstrap: "https://" + u.Hostname() + u.Path}, nil
		}
		return repoURL{remote: arg}, nil
	}
	if strings.HasPrefix(arg, "/") || strings.HasPrefix(arg, ".") || strings.HasPrefix(arg, "~") {
		return repoURL{remote: arg}, nil
	}
	if m := scpRepo.FindStringSubmatch(arg); m != nil {
		path := strings.TrimSuffix(strings.TrimPrefix(m[2], "/"), ".git")
		return repoURL{remote: arg, bootstrap: "https://" + m[1] + "/" + path + ".git"}, nil
	}
	return repoURL{}, fmt.Errorf("%q is not a repository: give a GitHub user, user/repo, a git URL or a path", arg)
}

// repoKey is the host and path of a git URL, equal for every way of reaching
// the same repository.
func repoKey(raw string) string {
	host, path := "", strings.TrimPrefix(raw, "file://")
	if u, err := url.Parse(path); err == nil && u.Host != "" {
		host, path = u.Hostname(), u.Path
	} else if m := scpRepo.FindStringSubmatch(path); m != nil {
		host, path = m[1], "/"+strings.TrimPrefix(m[2], "/")
	}
	return strings.ToLower(host) + strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
}

// cloneRepo makes dir a clone of repo, reusing one that is already there.
func cloneRepo(repo repoURL, branch, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("reading clone destination: %w", err)
	}
	if len(entries) > 0 {
		origin := gitOrigin(dir)
		if origin == "" || repoKey(origin) != repoKey(repo.remote) {
			return fmt.Errorf("%s exists and is not a clone of %s; use --dir", util.ShortenPath(dir), repo.remote)
		}
		fmt.Printf("Using existing clone at %s\n", util.ShortenPath(dir))
		return nil
	}

	if repo.bootstrap != "" {
		if gitClone(repo.bootstrap, branch, dir, "GIT_TERMINAL_PROMPT=0") == nil {
			return nil
		}
		fmt.Printf("Could not read %s anonymously; cloning %s\n", repo.bootstrap, repo.remote)
	}
	if err := gitClone(repo.remote, branch, dir); err != nil {
		hint := "load the key into ssh-agent or configure ~/.ssh/config"
		if isHTTP(repo.remote) {
			hint = "for a private repo, run `gh auth login` or set up a credential helper"
		} else if repo.bootstrap == "" {
			hint = "check the path"
		}
		return fmt.Errorf("cloning %s: %w (%s)", repo.remote, err, hint)
	}
	return nil
}

func gitClone(from, branch, dir string, env ...string) error {
	args := []string{"clone"}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	cmd := util.Command("git", append(args, "--", from, dir)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// gitOrigin is the origin of the clone whose top directory is dir, as written
// in its config, or empty when dir is no such clone.
func gitOrigin(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return ""
	}
	out, err := util.Command("git", "-C", dir, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func isHTTP(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

// switchRemote moves a clone made through the bootstrap URL to the remote it
// should have, once the credentials set up so far can reach it.
func switchRemote(repo repoURL, dir string, batch bool) error {
	origin := gitOrigin(dir)
	if repo.bootstrap == "" || repo.remote == repo.bootstrap || !isHTTP(origin) {
		return nil
	}

	cmd := util.Command("git", "ls-remote", "--", repo.remote, "HEAD")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if batch && os.Getenv("GIT_SSH_COMMAND") == "" {
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		reason, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if reason == "" {
			reason = err.Error()
		}
		fmt.Fprintf(os.Stderr, "%s Could not reach %s (%s); origin stays %s.\nSwitch later with: git -C %s remote set-url origin %s\n",
			color.YellowString("Warning:"), repo.remote, strings.TrimSpace(reason), origin, util.ShortenPath(dir), repo.remote)
		return nil
	}

	if err := util.Command("git", "-C", dir, "remote", "set-url", "origin", repo.remote).Run(); err != nil {
		return fmt.Errorf("switching origin to %s: %w", repo.remote, err)
	}
	fmt.Printf("Switched origin to %s\n", repo.remote)
	return nil
}
