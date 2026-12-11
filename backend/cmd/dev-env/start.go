package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/term"
)

func start(output string) error {
	root, err := filepath.Abs("..")
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "docker-compose.yml")); err != nil {
		return errors.New("run go -C backend run ./cmd/dev-env -start from the repository root")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("install and start Docker with Compose before launching JobPilot")
	}

	envFile := output
	if !filepath.IsAbs(envFile) {
		envFile = filepath.Join(root, output)
	}
	if _, err := os.Stat(envFile); errors.Is(err, os.ErrNotExist) {
		password := os.Getenv("JOBPILOT_DEV_PASSWORD")
		if password == "" {
			password, err = promptPassword()
			if err != nil {
				return err
			}
		}
		if err := create(envFile, password); err != nil {
			return err
		}
		fmt.Println("Development login username: jobpilot")
	} else if err != nil {
		return err
	}

	if err := compose(root, envFile, "up", "-d", "--wait", "--wait-timeout", "120", "ollama"); err != nil {
		return fmt.Errorf("start Ollama: %w", err)
	}
	if err := compose(root, envFile, "exec", "-T", "ollama", "sh", "-ec",
		`ollama show "$JOBPILOT_OLLAMA_MODEL" >/dev/null 2>&1 || ollama pull "$JOBPILOT_OLLAMA_MODEL"`); err != nil {
		return fmt.Errorf("prepare the Ollama model: %w", err)
	}
	if err := compose(root, envFile, "up", "-d", "--build", "--wait", "--wait-timeout", "180"); err != nil {
		return fmt.Errorf("start JobPilot: %w", err)
	}
	fmt.Println("Loading the Ollama model into memory. The first load can take a few minutes.")
	if err := compose(root, envFile, "exec", "-T", "ai-worker", "python", "-c", warmOllama); err != nil {
		return fmt.Errorf("load the Ollama model: %w", err)
	}
	fmt.Println("Open JobPilot in your browser using this address.")
	return compose(root, envFile, "port", "frontend", "8080")
}

const warmOllama = `
import json
import os
from urllib.request import Request, urlopen

request = Request(
    "http://ollama:11434/api/generate",
    data=json.dumps({"model": os.environ["LLM_EXTRACTION_MODEL"], "stream": False}).encode(),
    headers={"Content-Type": "application/json"},
)
with urlopen(request, timeout=240) as response:
    if not json.load(response).get("done"):
        raise RuntimeError("Ollama did not finish loading the model")
`

func promptPassword() (string, error) {
	terminal := int(os.Stdin.Fd())
	if !term.IsTerminal(terminal) {
		return "", errors.New("use an interactive terminal to choose your password, or set JOBPILOT_DEV_PASSWORD")
	}
	fmt.Fprint(os.Stderr, "Choose a JobPilot password: ")
	password, err := term.ReadPassword(terminal)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if len(password) == 0 || len(password) > 72 {
		return "", errors.New("password must be between 1 and 72 UTF-8 bytes")
	}
	fmt.Fprint(os.Stderr, "Confirm password: ")
	confirmation, err := term.ReadPassword(terminal)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(password) != string(confirmation) {
		return "", errors.New("passwords did not match")
	}
	return string(password), nil
}

func compose(root, envFile string, args ...string) error {
	options := []string{"compose", "--env-file", envFile, "-f", "docker-compose.yml", "-f", "deploy/docker/compose.ollama.yml", "--profile", "full"}
	command := exec.Command("docker", append(options, args...)...)
	command.Dir = root
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	return command.Run()
}
