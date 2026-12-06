package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strings"
)

// Default location of the settings file inside the container; mount a folder at /config to use it.
const defaultSecretsFile = "/config/secrets-glowmarkt.env"

// loadSecretsFile reads KEY=value lines from a settings file into the environment, so passwords
// and tokens can live in a file on a mounted volume instead of in the container definition.
// The path is $secretsFile, or /config/secrets-glowmarkt.env if that exists. Variables already set in the
// environment take precedence over the file.
func loadSecretsFile() {
	path := os.Getenv("secretsFile")
	explicit := path != ""
	if !explicit {
		path = defaultSecretsFile
	}

	f, err := os.Open(path)
	if err != nil {
		if !explicit && os.IsNotExist(err) {
			return
		}
		log.Fatalf("Can't read settings file %s: %v", path, err)
	}
	defer f.Close()

	loaded := 0
	scanner := bufio.NewScanner(f)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			log.Fatalf("%s line %d: expected KEY=value", path, lineNo)
		}
		key = strings.TrimSpace(key)
		value = unquote(strings.TrimSpace(value))
		if os.Getenv(key) != "" {
			continue // explicitly set environment wins
		}
		os.Setenv(key, value)
		loaded++
	}
	if err := scanner.Err(); err != nil {
		log.Fatalf("Can't read settings file %s: %v", path, err)
	}
	fmt.Printf("Loaded %d settings from %s\n", loaded, path)
}

// unquote strips one pair of matching surrounding quotes, if present.
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
