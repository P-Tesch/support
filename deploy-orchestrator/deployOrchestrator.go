package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/P-Tesch/deploy-orchestrator/components"
	"github.com/P-Tesch/deploy-orchestrator/config"
	"github.com/P-Tesch/deploy-orchestrator/parallel"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sync/errgroup"
)

func main() {
	clear := flag.Bool("clear", false, "Limpar cache local de reposítorios")
	verbose := flag.Bool("v", false, "Ativar log verboso")
	rollback := flag.Bool("rollback", false, "Rollback da aplicação")
	flag.Parse()

	if *clear {
		os.RemoveAll("/tmp/deploy-orchestrator/")
		return
	}

	config, err := config.LoadConfig()
	if err != nil {
		panic(err.Error())
	}

	host, tasks := selectOptions(config)

	if *rollback {
		if err := runRollback(config, host, tasks, *verbose); err != nil {
			panic(err.Error())
		}
		return
	}

	clonePath, sha, err := cloneRepository(config.Hosts[host])
	if err != nil {
		panic(err)
	}

	hostConfig := config.Hosts[host]
	deployRoot := hostConfig.DeployPath
	sharedPath := hostConfig.DeployPath + "/shared"
	hostConfig.DeployPath += "/" + sha
	err = os.RemoveAll(hostConfig.DeployPath)
	if err != nil {
		panic(err.Error())
	}
	config.Hosts[host] = hostConfig

	sshClient, err := buildSSH(config.Hosts[host])
	if err != nil {
		panic(err)
	}
	defer sshClient.Close()

	logger := parallel.NewLogger(*verbose)
	defer logger.Close()
	go logger.Run()

	g, ctx := errgroup.WithContext(context.Background())
	runner := parallel.Runner{
		Host:       config.Hosts[host],
		Logger:     logger,
		Ctx:        ctx,
		ClonePath:  clonePath,
		SSHClient:  sshClient,
		SharedPath: sharedPath,
	}

	for _, task := range tasks {
		g.Go(func() error {
			return runner.RunTaskSteps(config.Tasks[task], task)
		})
	}

	if err := g.Wait(); err != nil {
		logger.Info(parallel.LogMessage{Task: "error", Text: "Deploy falhou: " + err.Error()})
		return
	}

	for index, task := range tasks {
		logger.Info(parallel.LogMessage{Task: "symlink", Text: fmt.Sprintf("Criando link simbólico %s/%s (%s)", strconv.Itoa(index+1), strconv.Itoa(len(tasks)), task)})
		if err := symlink(config.Tasks[task], config.Hosts[host], sshClient); err != nil {
			logger.Info(parallel.LogMessage{Task: "error", Text: "Falha ao criar symlink: " + err.Error()})
			return
		}
		logger.Info(parallel.LogMessage{Task: "symlink", Text: "Concluído"})
	}

	g, ctx = errgroup.WithContext(context.Background())
	runner.Ctx = ctx
	for _, task := range tasks {
		g.Go(func() error {
			return runner.RunTaskAfter(config.Tasks[task], task)
		})
	}

	if err := g.Wait(); err != nil {
		logger.Info(parallel.LogMessage{Task: "error", Text: "Deploy falhou: " + err.Error()})
		return
	}

	if err := cleanReleases(config, host, deployRoot, sshClient, logger); err != nil {
		logger.Info(parallel.LogMessage{Task: "cleanup", Text: "Falha ao limpar releases antigos: " + err.Error()})
	}
}

func selectOptions(config *config.DeployConfig) (string, []string) {
	hostNames := []string{}
	for hostName := range config.Hosts {
		hostNames = append(hostNames, hostName)
	}
	hosts, err := tea.NewProgram(components.InitialSingleModel(hostNames, "Selecione o host em que deseja fazer deploy")).Run()
	if err != nil {
		panic(err.Error())
	}

	hostsModel, ok := hosts.(components.SingleModel)
	if !ok {
		panic("unexpected model type returned from program")
	}

	taskNames := []string{}
	for taskName := range config.Tasks {
		taskNames = append(taskNames, taskName)
	}
	tasks, err := tea.NewProgram(components.InitialModel(taskNames, "Selecione as tasks que deseja executar")).Run()
	if err != nil {
		panic(err.Error())
	}

	tasksModel, ok := tasks.(components.Model)
	if !ok {
		panic("unexpected model type returned from program")
	}

	return hostsModel.Choice, tasksModel.Choices
}

func cloneRepository(host config.HostConfig) (string, string, error) {
	shaCmd := exec.Command("git", "rev-parse", "origin/"+host.Branch)
	shaCmd.Dir = host.LocalPath
	sha, err := shaCmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return "", "", fmt.Errorf("%s", exitErr.Stderr)
		}

		return "", "", err
	}
	sha = bytes.TrimSpace(sha)
	fmt.Printf("Commit selecionado: %s\n", string(sha))

	path := "/tmp/deploy-orchestrator/" + string(sha)

	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		fmt.Println("Commit já clonado")
		return path, string(sha), nil
	}

	cmd := exec.Command("git", "worktree", "add", "--detach", path, string(sha))
	cmd.Dir = host.LocalPath
	fmt.Println("Clonando repositório")
	_, err = cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return "", "", fmt.Errorf("%s", exitErr.Stderr)
		}

		return "", "", err
	}

	return path, string(sha), nil
}

func buildSSH(host config.HostConfig) (*ssh.Client, error) {
	if host.SSH == nil {
		return nil, errors.New("SSH não configurado para o host")
	}

	auth := []ssh.AuthMethod{}

	if host.SSH.Key != "" {
		signer, err := loadSSHKey(host.SSH.Key, host.SSH.Passphrase)
		if err != nil {
			return nil, err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}

	if host.SSH.Password != "" {
		auth = append(auth, ssh.Password(host.SSH.Password))
	}

	if len(auth) == 0 {
		return nil, errors.New("SSH sem método de autenticação: informe 'key' ou 'password'")
	}

	clientConf := &ssh.ClientConfig{
		User:            host.SSH.User,
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}

	client, err := ssh.Dial("tcp", host.SSH.Address+":"+strconv.Itoa(host.SSH.Port), clientConf)
	if err != nil {
		return nil, err
	}

	return client, nil
}

func loadSSHKey(path string, passphrase string) (ssh.Signer, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("falha ao resolver diretório home para a chave SSH: %w", err)
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}

	keyBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("falha ao ler chave SSH %s: %w", path, err)
	}

	var signer ssh.Signer
	if passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey(keyBytes)
	}

	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		return nil, fmt.Errorf("chave SSH %s é criptografada: informe 'passphrase' no ssh.yaml", path)
	}
	if err != nil {
		return nil, fmt.Errorf("falha ao interpretar chave SSH %s: %w", path, err)
	}

	return signer, nil
}

func symlink(task config.TaskConfig, host config.HostConfig, sshClient *ssh.Client) error {
	deployDir := host.DeployPath + task.DeployPath
	releaseDir := host.ReleasePath + task.ReleasePath

	client, err := sftp.NewClient(sshClient)
	if err != nil {
		return err
	}
	defer client.Close()

	client.Remove(releaseDir)
	if err := client.Symlink(deployDir, releaseDir); err != nil {
		return err
	}

	return nil
}
