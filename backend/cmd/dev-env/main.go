// dev-env creates a fresh Compose environment for local development.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"

	"golang.org/x/crypto/bcrypt"
)

func main() {
	output := flag.String("output", ".env", "new environment file")
	launch := flag.Bool("start", false, "start JobPilot and Ollama from the repository")
	flag.Parse()
	var err error
	if *launch {
		err = start(*output)
	} else {
		err = create(*output, os.Getenv("JOBPILOT_DEV_PASSWORD"))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func create(output, password string) error {
	generated := password == ""
	if generated {
		password = secret(18)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return fmt.Errorf("hash development password: %w", err)
	}
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintf(file,
		"POSTGRES_USER=jobpilot\nPOSTGRES_DB=jobpilot\nPOSTGRES_PASSWORD=%s\nAUTH_USERNAME=jobpilot\nAUTH_PASSWORD_HASH='%s'\nAUTH_JWT_SECRET=%s\nAI_WORKER_INTERNAL_TOKEN=%s\nJWT_TTL=30m\n",
		secret(24), hash, secret(32), secret(32),
	)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.Join(err, os.Remove(output))
	}
	fmt.Println("Created", output)
	if generated {
		fmt.Println("Development login username: jobpilot")
		fmt.Println("Development login password:", password)
	}
	return nil
}

func secret(length int) string {
	value := make([]byte, length)
	// Go 1.25's crypto/rand.Read fills the buffer or terminates the process.
	_, _ = rand.Read(value)
	return hex.EncodeToString(value)
}
