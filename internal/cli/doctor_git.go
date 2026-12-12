package cli

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Git adds vendor suffixes to its numeric version, including Apple Git and
// Git for Windows.  The minimum follows rev-parse --path-format (Git 2.31).
var gitVersionPattern = regexp.MustCompile(`^git version ([0-9]+)\.([0-9]+)\.([0-9]+)([. +()-][^\r\n]*)?$`)

// compareVersionNumbers compares three decimal captures against a minimum.
func compareVersionNumbers(match []string, minimum [3]int) (int, bool) {
	if len(match) < 4 {
		return 0, false
	}
	var numbers [3]int
	for i := range numbers {
		n, err := strconv.Atoi(match[i+1])
		if err != nil {
			return 0, false
		}
		numbers[i] = n
	}
	return slices.Compare(numbers[:], minimum[:]), true
}

func (r *doctorReport) checkGit() {
	const advice = "Install a maintained Git package with the latest security fixes, version 2.31.0 or later. Git is needed for repository reviews and `critty tmp`; standalone documents and attachment-only reviews can run without it."
	bin, err := lookPath("git")
	if err != nil {
		r.add("git/version", "warn", "Git is not available on PATH", advice)
		return
	}
	out, err := doctorOutput(bin, "--version")
	if err != nil {
		r.add("git/version", "warn", "could not run Git at "+bin, advice)
		return
	}
	version := strings.TrimSpace(string(out))
	match := gitVersionPattern.FindStringSubmatch(version)
	order, ok := compareVersionNumbers(match, [3]int{2, 31, 0})
	if !ok {
		r.add("git/version", "warn", "could not determine the Git version at "+bin, advice)
		return
	}
	status := "ok"
	message := fmt.Sprintf("%s at %s; minimum 2.31.0", version, bin)
	if order < 0 {
		status = "warn"
		message += "; too old for all Git workflows"
	} else if strings.HasPrefix(match[4], ".rc") || strings.HasPrefix(match[4], "-rc") {
		status = "warn"
		message += "; release candidate, use a released version"
	}
	if status == "ok" {
		r.add("git/version", status, message, "This is a feature-version check, not a security audit. Prefer a maintained package with current security fixes.")
		return
	}
	r.add("git/version", status, message, advice)
}

// gh 2.48.0 introduced the api --slurp option used for paginated PR data.
var ghVersionPattern = regexp.MustCompile(`^gh version ([0-9]+)\.([0-9]+)\.([0-9]+)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?( \([^\r\n]*\))?$`)

func (r *doctorReport) checkGitHubCLI() {
	const check = "github/gh"
	const advice = "Install GitHub CLI 2.48.0 or later to review pull requests with `critty pr`."
	path, err := lookPath("gh")
	if err != nil {
		r.add(check, "warn", "gh not found on PATH", advice)
		return
	}
	out, err := doctorOutput(path, "--version")
	if err != nil {
		r.add(check, "warn", "could not run gh at "+path, advice)
		return
	}
	line, _, _ := strings.Cut(string(out), "\n")
	line = strings.TrimSpace(line)
	match := ghVersionPattern.FindStringSubmatch(line)
	order, ok := compareVersionNumbers(match, [3]int{2, 48, 0})
	if !ok {
		r.add(check, "warn", "could not determine the GitHub CLI version at "+path, advice)
		return
	}
	message := fmt.Sprintf("%s at %s; minimum 2.48.0", line, path)
	if order < 0 || order == 0 && match[4] != "" {
		r.add(check, "warn", message+"; too old for pull request reviews", advice)
		return
	}
	r.add(check, "ok", message, "")
}

func (r *doctorReport) checkGHQ() {
	const check = "github/ghq"
	path, err := lookPath("ghq")
	if err != nil {
		r.add(check, "info", "not on PATH (optional repository finder)", "")
		return
	}
	r.add(check, "ok", "available: "+path, "")
}
