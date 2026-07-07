package main

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/P-Tesch/deploy-orchestrator/config"
	"github.com/P-Tesch/deploy-orchestrator/parallel"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const keepUnusedReleases = 3

type releaseFolder struct {
	Name    string
	ModTime time.Time
}

func cleanReleases(cfg *config.DeployConfig, host string, deployRoot string, sshClient *ssh.Client, logger *parallel.Logger) error {
	hostConfig := cfg.Hosts[host]

	client, err := sftp.NewClient(sshClient)
	if err != nil {
		return err
	}
	defer client.Close()

	usedShas := usedReleases(cfg, hostConfig, deployRoot, client, logger)

	entries, err := client.ReadDir(deployRoot)
	if err != nil {
		return err
	}

	unused := []releaseFolder{}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "shared" || usedShas[entry.Name()] {
			continue
		}

		unused = append(unused, releaseFolder{Name: entry.Name(), ModTime: entry.ModTime()})
	}

	sort.Slice(unused, func(i, j int) bool {
		return unused[i].ModTime.After(unused[j].ModTime)
	})

	if len(unused) <= keepUnusedReleases {
		return nil
	}

	for _, folder := range unused[keepUnusedReleases:] {
		removeRelease(sshClient, deployRoot, folder.Name, logger)
	}

	return nil
}

func usedReleases(cfg *config.DeployConfig, hostConfig config.HostConfig, deployRoot string, client *sftp.Client, logger *parallel.Logger) map[string]bool {
	used := map[string]bool{}
	prefix := deployRoot + "/"

	for taskName, task := range cfg.Tasks {
		releaseDir := hostConfig.ReleasePath + task.ReleasePath

		target, err := client.ReadLink(releaseDir)
		if err != nil {
			logger.Debug(parallel.LogMessage{Task: "cleanup", Text: "Não foi possível ler o link de " + taskName + ": " + err.Error()})
			continue
		}

		if !strings.HasPrefix(target, prefix) {
			continue
		}

		sha := strings.SplitN(strings.TrimPrefix(target, prefix), "/", 2)[0]
		if sha != "" {
			used[sha] = true
		}
	}

	return used
}

func removeRelease(sshClient *ssh.Client, deployRoot string, name string, logger *parallel.Logger) {
	fullPath := deployRoot + "/" + name

	logger.Info(parallel.LogMessage{Task: "cleanup", Text: "Removendo release antigo " + name})

	session, err := sshClient.NewSession()
	if err != nil {
		logger.Info(parallel.LogMessage{Task: "cleanup", Text: "Falha ao abrir sessão para remover " + name + ": " + err.Error()})
		return
	}
	defer session.Close()

	if out, err := session.CombinedOutput("rm -rf " + strconv.Quote(fullPath)); err != nil {
		logger.Info(parallel.LogMessage{Task: "cleanup", Text: "Falha ao remover " + name + ": " + string(out)})
	}
}
