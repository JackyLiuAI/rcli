package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

type pathType string

const (
	typeFile    pathType = "file"
	typeDir     pathType = "dir"
	typeMissing pathType = "missing"
)

type commandConfig struct {
	action string
	host   string
	port   int
	local  string
	remote string
}

type appConfig struct {
	Servers []serverConfig `json:"servers"`
}

type serverConfig struct {
	Name string `json:"name"`
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

const exampleConfig = `{
  "servers": [
    {
      "name": "prod",
      "host": "user@host",
      "port": 22
    }
  ]
}
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return errors.New("ERROR: missing command")
	}

	if args[0] == "install" {
		return installExampleConfig()
	}

	cfg, err := parseArgs(args)
	if err != nil {
		printUsage()
		return err
	}

	if err := checkDependency("ssh"); err != nil {
		return err
	}
	if err := checkDependency("rsync"); err != nil {
		return err
	}

	switch cfg.action {
	case "get":
		return doGet(cfg)
	case "put":
		return doPut(cfg)
	default:
		printUsage()
		return fmt.Errorf("ERROR: unsupported command: %s", cfg.action)
	}
}

func installExampleConfig() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("ERROR: cannot find home directory: %w", err)
	}
	if home == "" {
		return errors.New("ERROR: cannot find home directory")
	}

	configDir := filepath.Join(home, ".rcli")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("ERROR: cannot create config directory %s: %w", configDir, err)
	}

	configPath := filepath.Join(configDir, "config.example.json")
	if _, err := os.Stat(configPath); err == nil {
		fmt.Fprintf(os.Stderr, "Example config already exists: %s\n", configPath)
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("ERROR: cannot inspect example config %s: %w", configPath, err)
	}

	if err := os.WriteFile(configPath, []byte(exampleConfig), 0644); err != nil {
		return fmt.Errorf("ERROR: cannot write example config %s: %w", configPath, err)
	}

	fmt.Fprintf(os.Stderr, "Created example config: %s\n", configPath)
	return nil
}

func parseArgs(args []string) (commandConfig, error) {
	action := args[0]
	fs := flag.NewFlagSet(action, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var cfg commandConfig
	cfg.action = action
	fs.StringVar(&cfg.host, "host", "", "SSH target, for example user@example.com")
	fs.StringVar(&cfg.local, "local", "", "local path")
	fs.StringVar(&cfg.local, "l", "", "local path")
	fs.StringVar(&cfg.remote, "remote", "", "remote path or user@host:/path")
	fs.StringVar(&cfg.remote, "r", "", "remote path or user@host:/path")

	if err := fs.Parse(args[1:]); err != nil {
		return commandConfig{}, err
	}

	if action != "get" && action != "put" {
		return commandConfig{}, fmt.Errorf("ERROR: unsupported command: %s", action)
	}
	if cfg.local == "" {
		cfg.local = "."
	}
	if cfg.remote == "" {
		return commandConfig{}, errors.New("ERROR: --remote is required")
	}

	if host, remotePath, ok := splitRemoteSpec(cfg.remote); ok {
		if cfg.host != "" && cfg.host != host {
			return commandConfig{}, errors.New("ERROR: --host conflicts with host in --remote")
		}
		cfg.host = host
		cfg.remote = remotePath
	}

	resolvedHost, resolvedPort, err := resolveServer(cfg.host)
	if err != nil {
		return commandConfig{}, err
	}
	cfg.host = resolvedHost
	cfg.port = resolvedPort
	if cfg.host == "" {
		return commandConfig{}, errors.New("ERROR: --host is required unless --remote uses user@host:/path or config has exactly one server")
	}

	return cfg, nil
}

func resolveServer(value string) (string, int, error) {
	cfg, loaded, err := loadConfig()
	if err != nil {
		return "", 0, err
	}
	if !loaded {
		return value, 0, nil
	}

	if value != "" {
		for _, server := range cfg.Servers {
			if server.Name == value {
				if server.Host == "" {
					return "", 0, fmt.Errorf("ERROR: config server %q has empty host", value)
				}
				if !validConfigPort(server.Port) {
					return "", 0, fmt.Errorf("ERROR: config server %q has invalid port: %d", value, server.Port)
				}
				return server.Host, server.Port, nil
			}
		}
		return value, 0, nil
	}

	if len(cfg.Servers) == 1 {
		if cfg.Servers[0].Host == "" {
			return "", 0, errors.New("ERROR: config has one server but its host is empty")
		}
		if !validConfigPort(cfg.Servers[0].Port) {
			return "", 0, fmt.Errorf("ERROR: config server %q has invalid port: %d", cfg.Servers[0].Name, cfg.Servers[0].Port)
		}
		return cfg.Servers[0].Host, cfg.Servers[0].Port, nil
	}
	if len(cfg.Servers) > 1 {
		return "", 0, errors.New("ERROR: multiple servers configured; --host is required")
	}
	return "", 0, nil
}

func loadConfig() (appConfig, bool, error) {
	for _, p := range configPaths() {
		data, err := os.ReadFile(p)
		if err == nil {
			var cfg appConfig
			if err := json.Unmarshal(data, &cfg); err != nil {
				return appConfig{}, false, fmt.Errorf("ERROR: invalid config file %s: %w", p, err)
			}
			return cfg, true, nil
		}
		if !os.IsNotExist(err) {
			return appConfig{}, false, fmt.Errorf("ERROR: cannot read config file %s: %w", p, err)
		}
	}
	return appConfig{}, false, nil
}

func validConfigPort(port int) bool {
	return port == 0 || (port >= 1 && port <= 65535)
}

func configPaths() []string {
	paths := []string{"rcli.json", ".rcli.json"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, ".rcli", "config.json"))
	}
	return paths
}

func doGet(cfg commandConfig) error {
	remoteKind, err := remotePathType(cfg.host, cfg.port, cfg.remote)
	if err != nil {
		return fmt.Errorf("ERROR: SSH connection failed: %w", err)
	}
	if remoteKind == typeMissing {
		return fmt.Errorf("ERROR: remote path does not exist: %s", cfg.remote)
	}

	localKind, err := localPathType(cfg.local)
	if err != nil {
		return err
	}

	switch remoteKind {
	case typeDir:
		if localKind == typeFile {
			return fmt.Errorf("ERROR: local path is a file, cannot download directory into it: %s", cfg.local)
		}
		if localKind == typeMissing {
			if err := os.MkdirAll(cfg.local, 0755); err != nil {
				return err
			}
		}
		targetDir := filepath.Join(cfg.local, path.Base(cfg.remote))
		if exists, err := localExists(targetDir); err != nil {
			return err
		} else if exists {
			ok, err := confirmOverwrite("local directory exists and may contain overwritten files", targetDir)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("ERROR: operation cancelled")
			}
		}
		return runRsync(cfg.port, remoteSource(cfg.host, cfg.remote), ensureTrailingSeparator(cfg.local))
	case typeFile:
		dest, err := getFileDestination(cfg.local, localKind, path.Base(cfg.remote))
		if err != nil {
			return err
		}
		if exists, err := localExists(dest); err != nil {
			return err
		} else if exists {
			ok, err := confirmOverwrite("local file exists", dest)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("ERROR: operation cancelled")
			}
		}

		rsyncDest := cfg.local
		if localKind == typeDir {
			rsyncDest = ensureTrailingSeparator(cfg.local)
		}
		return runRsync(cfg.port, remoteSource(cfg.host, cfg.remote), rsyncDest)
	default:
		return fmt.Errorf("ERROR: unsupported remote path type: %s", remoteKind)
	}
}

func doPut(cfg commandConfig) error {
	localKind, err := localPathType(cfg.local)
	if err != nil {
		return err
	}
	if localKind == typeMissing {
		return fmt.Errorf("ERROR: local path does not exist: %s", cfg.local)
	}

	remoteKind, err := remotePathType(cfg.host, cfg.port, cfg.remote)
	if err != nil {
		return fmt.Errorf("ERROR: SSH connection failed: %w", err)
	}

	switch localKind {
	case typeDir:
		if remoteKind == typeFile {
			return fmt.Errorf("ERROR: remote path is a file, cannot upload directory into it: %s", cfg.remote)
		}
		if remoteKind == typeDir {
			ok, err := confirmOverwrite("remote directory exists and may contain overwritten files", cfg.remote)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("ERROR: operation cancelled")
			}
		}
		return runRsync(cfg.port, cfg.local, remoteSource(cfg.host, ensureTrailingSlash(cfg.remote)))
	case typeFile:
		dest := cfg.remote
		if remoteKind == typeDir {
			dest = path.Join(cfg.remote, filepath.Base(cfg.local))
		}
		if remoteKind == typeFile || remoteKind == typeDir {
			targetKind, err := remotePathType(cfg.host, cfg.port, dest)
			if err != nil {
				return fmt.Errorf("ERROR: SSH connection failed: %w", err)
			}
			if targetKind == typeFile {
				ok, err := confirmOverwrite("remote file exists", dest)
				if err != nil {
					return err
				}
				if !ok {
					return errors.New("ERROR: operation cancelled")
				}
			}
		}

		rsyncDest := remoteSource(cfg.host, cfg.remote)
		if remoteKind == typeDir {
			rsyncDest = remoteSource(cfg.host, ensureTrailingSlash(cfg.remote))
		}
		return runRsync(cfg.port, cfg.local, rsyncDest)
	default:
		return fmt.Errorf("ERROR: unsupported local path type: %s", localKind)
	}
}

func checkDependency(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("ERROR: required command not found: %s", name)
	}
	return nil
}

func localPathType(p string) (pathType, error) {
	info, err := os.Stat(p)
	if err == nil {
		if info.IsDir() {
			return typeDir, nil
		}
		return typeFile, nil
	}
	if os.IsNotExist(err) {
		return typeMissing, nil
	}
	return typeMissing, err
}

func remotePathType(host string, port int, remotePath string) (pathType, error) {
	quoted := shellQuote(remotePath)
	script := "if test -d " + quoted + "; then echo dir; elif test -e " + quoted + "; then echo file; else echo missing; fi"
	cmd := exec.Command("ssh", sshArgs(host, port, script)...)
	out, err := cmd.Output()
	if err != nil {
		return typeMissing, err
	}

	switch strings.TrimSpace(string(out)) {
	case "dir":
		return typeDir, nil
	case "file":
		return typeFile, nil
	case "missing":
		return typeMissing, nil
	default:
		return typeMissing, fmt.Errorf("unexpected remote path check output: %q", strings.TrimSpace(string(out)))
	}
}

func runRsync(port int, source, destination string) error {
	args := []string{
		"-az",
		"--info=progress2",
		"--human-readable",
		"-e",
		rsyncSSHCommand(port),
		source,
		destination,
	}
	cmd := exec.Command("rsync", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ERROR: rsync failed: %w", err)
	}
	return nil
}

func sshArgs(host string, port int, script string) []string {
	if port > 0 {
		return []string{"-p", fmt.Sprint(port), host, script}
	}
	return []string{host, script}
}

func rsyncSSHCommand(port int) string {
	if port > 0 {
		return "ssh -p " + fmt.Sprint(port)
	}
	return "ssh"
}

func getFileDestination(local string, localKind pathType, remoteBase string) (string, error) {
	switch localKind {
	case typeDir:
		return filepath.Join(local, remoteBase), nil
	case typeFile:
		return local, nil
	case typeMissing:
		return local, nil
	default:
		return "", fmt.Errorf("ERROR: unsupported local path type: %s", localKind)
	}
}

func localExists(p string) (bool, error) {
	_, err := os.Stat(p)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func confirmOverwrite(kind, target string) (bool, error) {
	if !isTerminalInput() {
		return false, fmt.Errorf("ERROR: %s: %s; refusing overwrite without interactive confirmation", kind, target)
	}

	fmt.Fprintf(os.Stderr, "WARNING: %s: %s\nOverwrite? [y/N] ", kind, target)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

func isTerminalInput() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func remoteSource(host, remotePath string) string {
	return host + ":" + remotePath
}

func ensureTrailingSeparator(p string) string {
	if strings.HasSuffix(p, string(os.PathSeparator)) {
		return p
	}
	return p + string(os.PathSeparator)
}

func ensureTrailingSlash(p string) string {
	if strings.HasSuffix(p, "/") {
		return p
	}
	return p + "/"
}

func splitRemoteSpec(value string) (host, remotePath string, ok bool) {
	colon := strings.Index(value, ":")
	if colon <= 0 {
		return "", "", false
	}
	prefix := value[:colon]
	if strings.Contains(prefix, "/") || strings.Contains(prefix, "\\") {
		return "", "", false
	}
	return prefix, value[colon+1:], true
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintln(os.Stderr, "  rcli get --host user@host --remote /remote/path --local /local/path")
	fmt.Fprintln(os.Stderr, "  rcli get -r user@host:/remote/path")
	fmt.Fprintln(os.Stderr, "  rcli put --host user@host --local /local/path --remote /remote/path")
	fmt.Fprintln(os.Stderr, "  rcli put -l /local/path -r user@host:/remote/path")
	fmt.Fprintln(os.Stderr, "  rcli install")
}
