package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
)

var versionPattern = regexp.MustCompile(`(?m)^  version: "([0-9]+\.[0-9]+\.[0-9]+)"\r?$`)

func parseVersion(data []byte) (string, error) {
	matches := versionPattern.FindAllSubmatch(data, -1)
	if len(matches) != 1 {
		return "", fmt.Errorf("build/config.yml must contain exactly one indented semantic version")
	}
	return string(matches[0][1]), nil
}

func updateWindowsVersion(version string) error {
	const path = "build/windows/info.json"
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var info struct {
		Fixed map[string]string            `json:"fixed"`
		Info  map[string]map[string]string `json:"info"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return err
	}
	if info.Fixed == nil || info.Info["0000"] == nil {
		return fmt.Errorf("missing Windows version metadata")
	}
	info.Fixed["file_version"] = version
	info.Info["0000"]["ProductVersion"] = version
	data, err = json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

func run(windows bool) error {
	data, err := os.ReadFile("build/config.yml")
	if err != nil {
		return err
	}
	version, err := parseVersion(data)
	if err != nil {
		return err
	}
	if windows {
		return updateWindowsVersion(version)
	}
	fmt.Println(version)
	return nil
}

func main() {
	windows := flag.Bool("windows", false, "update Windows resource version metadata")
	flag.Parse()
	if err := run(*windows); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
