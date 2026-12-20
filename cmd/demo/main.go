package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

func run() error {
	root, err := findProjectRoot()
	if err != nil {
		return err
	}
	if err := ensureTestEnv(root); err != nil {
		return err
	}

	seed, err := os.Open(filepath.Join(root, "seeds", "demo.sql"))
	if err != nil {
		return fmt.Errorf("open demo seed: %w", err)
	}
	defer seed.Close()

	fmt.Println("Starting PostgreSQL...")
	if err := runDocker(nil, "compose", "up", "-d", "postgres"); err != nil {
		return err
	}

	fmt.Println("Applying pending migrations...")
	if err := runDocker(nil, "compose", "run", "--rm", "api-supemock-migrate"); err != nil {
		return err
	}

	fmt.Println("Adding demo project and REST stubs...")
	if err := runDocker(seed, "compose", "exec", "-T", "postgres", "psql", "-U", "postgres_user", "-d", "postgres_db", "-v", "ON_ERROR_STOP=1"); err != nil {
		return fmt.Errorf("apply demo seed: %w", err)
	}

	fmt.Println("Building and starting the API and UI...")
	if err := runDocker(nil, "compose", "up", "--build", "-d", "--no-deps", "api-supermock", "supermock"); err != nil {
		return err
	}

	projectID, err := captureDocker("compose", "exec", "-T", "postgres", "psql", "-U", "postgres_user", "-d", "postgres_db", "-Atc", "SELECT p.id, h.hostname FROM projects p LEFT JOIN mock_hostnames h ON h.project_id=p.id WHERE p.name='SuperMock Demo'")
	if err != nil {
		return fmt.Errorf("read demo project ID: %w", err)
	}
	projectID, hostname, _ := strings.Cut(strings.TrimSpace(projectID), "|")
	if projectID == "" {
		return errors.New("demo project was not found after seeding")
	}

	fmt.Println()
	fmt.Printf("Demo project ID: %s\n", projectID)
	fmt.Println("UI: http://localhost:5173")
	if hostname == "demo" {
		fmt.Println("Demo URL (default domain): http://demo.mock.localhost:8080/demo/health")
	} else if hostname == "" {
		fmt.Println("The demo subdomain is unavailable. Use the project URLs below.")
	} else {
		fmt.Printf("Existing project subdomain preserved: %s\n", hostname)
	}
	fmt.Println("Public API sandboxes: http://localhost:8080/sandboxes")
	fmt.Println("API templates: Projects > Start from a template")
	fmt.Printf("Order demo: POST, GET and DELETE http://localhost:8080/projects/%s/demo/orders/42\n", projectID)
	fmt.Println("Demo guide: docs/demo.md")
	fmt.Printf("REST example: http://localhost:8080/projects/%s/demo/users/42\n", projectID)
	fmt.Printf("Query example: http://localhost:8080/projects/%s/demo/users/42?view=summary\n", projectID)
	fmt.Printf("Sequence example: call http://localhost:8080/projects/%s/demo/scenario repeatedly\n", projectID)
	return nil
}

func findProjectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	for {
		if fileExists(filepath.Join(dir, "go.mod")) && fileExists(filepath.Join(dir, "seeds", "demo.sql")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("run this command from the repository or one of its subdirectories")
		}
		dir = parent
	}
}

func ensureTestEnv(root string) error {
	testEnv := filepath.Join(root, "test.env")
	if fileExists(testEnv) {
		return nil
	}

	template, err := os.ReadFile(filepath.Join(root, "test.env.example"))
	if err != nil {
		return fmt.Errorf("read test.env.example: %w", err)
	}
	if err := createDemoCredentials(testEnv, template); err != nil {
		if fileExists(testEnv) {
			return nil
		}
		return fmt.Errorf("create local test.env: %w", err)
	}
	fmt.Println("Demo login details are in test.env (AUTH_USER and AUTH_PASSWORD)")
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func runDocker(stdin io.Reader, args ...string) error {
	cmd := exec.Command("docker", args...)
	cmd.Stdin = stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return dockerCommandError(args, err)
	}
	return nil
}

func captureDocker(args ...string) (string, error) {
	cmd := exec.Command("docker", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			return "", fmt.Errorf("%w: %s", dockerCommandError(args, err), strings.TrimSpace(stderr.String()))
		}
		return "", dockerCommandError(args, err)
	}
	return stdout.String(), nil
}

func dockerCommandError(args []string, err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return fmt.Errorf("docker %s exited with status %d", strings.Join(args, " "), exitErr.ExitCode())
	}
	return fmt.Errorf("run docker %s: %w", strings.Join(args, " "), err)
}
