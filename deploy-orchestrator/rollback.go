package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/P-Tesch/deploy-orchestrator/components"
	"github.com/P-Tesch/deploy-orchestrator/config"
	"github.com/P-Tesch/deploy-orchestrator/parallel"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sync/errgroup"
)

type releaseInfo struct {
	Hash    string
	ModTime time.Time
}

func listReleases(host config.HostConfig, sshClient *ssh.Client) ([]releaseInfo, error) {
	client, err := sftp.NewClient(sshClient)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	entries, err := client.ReadDir(host.DeployPath)
	if err != nil {
		return nil, err
	}

	releases := []releaseInfo{}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "shared" {
			continue
		}

		releases = append(releases, releaseInfo{Hash: entry.Name(), ModTime: entry.ModTime()})
	}

	sort.Slice(releases, func(i, j int) bool {
		return releases[i].ModTime.After(releases[j].ModTime)
	})

	return releases, nil
}

func runRollback(cfg *config.DeployConfig, host string, tasks []string, verbose bool) error {
	hostConfig := cfg.Hosts[host]

	sshClient, err := buildSSH(hostConfig)
	if err != nil {
		return err
	}
	defer sshClient.Close()

	releases, err := listReleases(hostConfig, sshClient)
	if err != nil {
		return fmt.Errorf("falha ao listar releases: %w", err)
	}
	if len(releases) == 0 {
		return errors.New("nenhum release encontrado para rollback")
	}

	options := make([]components.SingleOption, 0, len(releases))
	for _, release := range releases {
		options = append(options, components.SingleOption{
			Value: release.Hash,
			Label: release.Hash + "  " + release.ModTime.Format("2006-01-02 15:04:05"),
		})
	}

	result, err := tea.NewProgram(components.InitialSingleModelWithLabels(options, "Selecione o release para rollback")).Run()
	if err != nil {
		return err
	}

	releaseModel, ok := result.(components.SingleModel)
	if !ok {
		return errors.New("unexpected model type returned from program")
	}

	targetHash := releaseModel.Choice
	if targetHash == "" {
		return errors.New("nenhum release selecionado")
	}

	rollbackHostConfig := hostConfig
	rollbackHostConfig.DeployPath = hostConfig.DeployPath + "/" + targetHash

	logger := parallel.NewLogger(verbose)
	defer logger.Close()
	go logger.Run()

	for _, task := range tasks {
		logger.Info(parallel.LogMessage{Task: task, Text: "Apontando symlinks para " + targetHash})
		if err := symlink(cfg.Tasks[task], rollbackHostConfig, sshClient); err != nil {
			logger.Info(parallel.LogMessage{Task: task, Text: "Falha ao criar symlink: " + err.Error()})
			continue
		}
		logger.Info(parallel.LogMessage{Task: task, Text: "Concluído"})
	}

	clonePath := "/tmp/deploy-orchestrator/" + targetHash
	sharedPath := hostConfig.DeployPath + "/shared"
	g, ctx := errgroup.WithContext(context.Background())
	runner := parallel.Runner{
		Host:       hostConfig,
		Logger:     logger,
		Ctx:        ctx,
		ClonePath:  clonePath,
		SSHClient:  sshClient,
		SharedPath: sharedPath,
	}

	for _, task := range tasks {
		g.Go(func() error {
			return runner.RunTaskAfter(cfg.Tasks[task], task)
		})
	}

	if err := g.Wait(); err != nil {
		logger.Info(parallel.LogMessage{Task: "error", Text: "Deploy falhou: " + err.Error()})
	}

	return nil
}
