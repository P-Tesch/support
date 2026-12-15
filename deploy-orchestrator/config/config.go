package config

import (
	"errors"
	"os"

	"go.yaml.in/yaml/v4"
)

type DeployConfig struct {
	Hosts map[string]HostConfig `yaml:"hosts"`
	Tasks map[string]TaskConfig `yaml:"tasks"`
}

type HostConfig struct {
	ReleasePath string     `yaml:"release-path"`
	DeployPath  string     `yaml:"deploy-path"`
	LocalPath   string     `yaml:"local-path"`
	Branch      string     `yaml:"branch"`
	Env         string     `yaml:"env"`
	SSH         *SSHConfig `yaml:"ssh,omitempty"`
}

type SSHConfig struct {
	Address    string `yaml:"address"`
	User       string `yaml:"user,omitempty"`
	Port       int    `yaml:"port,omitempty"`
	Password   string `yaml:"password,omitempty"`
	Key        string `yaml:"key,omitempty"`
	Passphrase string `yaml:"passphrase,omitempty"`
}

type TaskConfig struct {
	ReleasePath string       `yaml:"release-path,omitempty"`
	DeployPath  string       `yaml:"deploy-path,omitempty"`
	LocalPath   string       `yaml:"local-path,omitempty"`
	Shared      []SharedPath `yaml:"shared,omitempty"`
	Steps       []Step       `yaml:"steps"`
	After       []Step       `yaml:"after,omitempty"`
}

type SharedPath struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

type Step struct {
	Command     string    `yaml:"command,omitempty"`
	Target      string    `yaml:"target,omitempty"`
	Copy        *CopyStep `yaml:"copy,omitempty"`
	Description string    `yaml:"description,omitempty"`
}

type CopyStep struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

type SSHFileConfig struct {
	Hosts map[string]SSHConfig `yaml:"hosts"`
}

func LoadConfig() (*DeployConfig, error) {
	contents, err := os.ReadFile("./deploy.yaml")
	if err != nil {
		return nil, errors.New("Failed to read deploy.yaml")
	}

	data := DeployConfig{}

	err = yaml.Unmarshal(contents, &data)
	if err != nil {
		return nil, errors.New("Failed to parse deploy.yaml")
	}

	if err := loadSSHConfig(&data); err != nil {
		return nil, err
	}

	return &data, nil
}

func loadSSHConfig(data *DeployConfig) error {
	contents, err := os.ReadFile("./ssh.yaml")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("Failed to read ssh.yaml")
	}

	sshData := SSHFileConfig{}
	if err := yaml.Unmarshal(contents, &sshData); err != nil {
		return errors.New("Failed to parse ssh.yaml")
	}

	for name, sshConfig := range sshData.Hosts {
		host, ok := data.Hosts[name]
		if !ok {
			continue
		}

		sshConfig := sshConfig
		host.SSH = &sshConfig
		data.Hosts[name] = host
	}

	return nil
}
