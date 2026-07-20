package parallel

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/P-Tesch/deploy-orchestrator/config"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type Runner struct {
	Host       config.HostConfig
	Logger     *Logger
	Ctx        context.Context
	ClonePath  string
	SSHClient  *ssh.Client
	SharedPath string
}

func (r *Runner) RunTaskSteps(task config.TaskConfig, taskName string) error {
	return r.runTask(task, taskName, task.Steps)
}

func (r *Runner) RunTaskAfter(task config.TaskConfig, taskName string) error {
	hostDeployPath := r.Host.DeployPath
	r.Host.DeployPath = r.Host.ReleasePath
	taskDeployPath := task.DeployPath
	task.DeployPath = task.ReleasePath
	err := r.runTask(task, taskName, task.After)
	task.DeployPath = hostDeployPath
	task.DeployPath = taskDeployPath
	return err
}

func (r *Runner) runTask(task config.TaskConfig, taskName string, steps []config.Step) error {
	for i, step := range steps {
		if r.Ctx.Err() != nil {
			return r.Ctx.Err()
		}

		r.Logger.Info(LogMessage{Task: taskName, Text: "Executando task " + strconv.Itoa(i+1) + "/" + strconv.Itoa(len(steps)) + " - " + step.Description})
		if step.Command != "" {
			err := r.runCommand(step, task, taskName)
			if err != nil {
				return err
			}
			continue
		}

		if step.Copy != nil {
			err := r.runCopy(step, task, taskName)
			if err != nil {
				return err
			}
			if err := r.linkShared(task, taskName); err != nil {
				return err
			}
			continue
		}
	}

	r.Logger.Info(LogMessage{Task: taskName, Text: "Concluído"})

	return nil
}

func (r *Runner) runCommand(step config.Step, task config.TaskConfig, taskName string) error {
	cmdStr := strings.ReplaceAll(step.Command, "{{env}}", r.Host.Env)
	cmd := exec.Command("sh", "-xc", cmdStr)
	switch step.Target {
	case "local":
		cmd.Dir = r.ClonePath + task.LocalPath
		out, err := cmd.CombinedOutput()
		if err != nil {
			r.Logger.Debug(LogMessage{Task: taskName, Text: string(out)})
			return err
		}

		r.Logger.Debug(LogMessage{Task: taskName, Text: string(out)})

	case "remote":
		if r.SSHClient != nil {
			session, err := r.SSHClient.NewSession()
			if err != nil {
				return err
			}
			defer session.Close()

			cmdStr = fmt.Sprintf(
				"cd %s && sh -c %s",
				strconv.Quote(r.Host.DeployPath+task.DeployPath),
				strconv.Quote(cmdStr),
			)

			out, err := session.CombinedOutput("sh -xc " + strconv.Quote(cmdStr))
			if err != nil {
				r.Logger.Debug(LogMessage{Task: taskName, Text: string(out)})
				return err
			}
			r.Logger.Debug(LogMessage{Task: taskName, Text: string(out)})
		} else {
			cmd.Dir = r.Host.DeployPath + task.DeployPath
		}
	}

	return nil
}

func (r *Runner) linkShared(task config.TaskConfig, taskName string) error {
	for _, s := range task.Shared {
		from := appendPath(r.SharedPath+task.DeployPath, s.From)
		to := appendPath(r.Host.DeployPath+task.DeployPath, s.To)
		source := appendPath(r.ClonePath+task.LocalPath, s.To)

		r.Logger.Info(LogMessage{Task: taskName, Text: "Linkando " + from + " -> " + to})

		client, err := sftp.NewClient(r.SSHClient)
		if err != nil {
			return err
		}
		defer client.Close()

		if err := ensureSharedSource(client, from, source); err != nil {
			return err
		}

		if err := client.MkdirAll(path.Dir(to)); err != nil {
			return err
		}

		session, err := r.SSHClient.NewSession()
		if err != nil {
			return err
		}

		if _, err = session.CombinedOutput("rm -rf " + strconv.Quote(to)); err != nil {
			return err
		}

		if err = client.Symlink(from, to); err != nil {
			return err
		}
	}

	return nil
}

func ensureSharedSource(client *sftp.Client, from, source string) error {
	if _, err := client.Lstat(from); err == nil {
		return nil
	}

	info, err := os.Stat(source)
	if err == nil && info.IsDir() {
		return client.MkdirAll(from)
	}

	if err := client.MkdirAll(path.Dir(from)); err != nil {
		return err
	}

	if err == nil {
		return copyRemoteFile(client, source, from)
	}

	return createEmptyRemoteFile(client, from)
}

func createEmptyRemoteFile(client *sftp.Client, dst string) error {
	f, err := client.Create(dst)
	if err != nil {
		return err
	}

	return f.Close()
}

func (r *Runner) runCopy(step config.Step, task config.TaskConfig, taskName string) error {
	src := appendPath(r.ClonePath+task.LocalPath, step.Copy.From)
	dst := appendPath(r.Host.DeployPath+task.DeployPath, step.Copy.To)

	r.Logger.Info(LogMessage{Task: taskName, Text: "Copiando " + src + " -> " + dst})

	return r.copyRemote(src, dst)
}

func appendPath(base, part string) string {
	if part == "." || part == "" {
		return base
	}

	return base + part
}

func (r *Runner) copyRemote(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		client, err := sftp.NewClient(r.SSHClient)
		if err != nil {
			return err
		}
		defer client.Close()

		if err := client.MkdirAll(path.Dir(dst)); err != nil {
			return err
		}
		return copyRemoteFile(client, src, dst)
	}

	return r.copyRemoteDirTar(src, dst)
}

func (r *Runner) copyRemoteDirTar(src, dst string) error {
	session, err := r.SSHClient.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()

	stdin, err := session.StdinPipe()
	if err != nil {
		return err
	}

	var stderr bytes.Buffer
	session.Stderr = &stderr

	remoteCmd := fmt.Sprintf(
		"mkdir -p %s && tar -xzf - -C %s",
		strconv.Quote(dst),
		strconv.Quote(dst),
	)
	if err := session.Start(remoteCmd); err != nil {
		return err
	}

	tarErrCh := make(chan error, 1)
	go func() {
		tarErrCh <- writeTarGz(src, stdin)
		stdin.Close()
	}()

	waitErr := session.Wait()
	tarErr := <-tarErrCh

	if tarErr != nil {
		return fmt.Errorf("erro compactando %s: %w", src, tarErr)
	}
	if waitErr != nil {
		return fmt.Errorf("erro extraindo tar remoto: %w (%s)", waitErr, stderr.String())
	}

	return nil
}

func writeTarGz(src string, w io.Writer) error {
	gw := gzip.NewWriter(w)
	tw := tar.NewWriter(gw)

	walkErr := filepath.Walk(src, func(currentPath string, entry os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(src, currentPath)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		var linkTarget string
		if entry.Mode()&os.ModeSymlink != 0 {
			linkTarget, err = os.Readlink(currentPath)
			if err != nil {
				return err
			}
		}

		header, err := tar.FileInfoHeader(entry, linkTarget)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)

		if err := tw.WriteHeader(header); err != nil {
			return err
		}

		if entry.Mode().IsRegular() {
			f, err := os.Open(currentPath)
			if err != nil {
				return err
			}
			defer f.Close()

			if _, err := io.Copy(tw, f); err != nil {
				return err
			}
		}

		return nil
	})
	if walkErr != nil {
		tw.Close()
		gw.Close()
		return walkErr
	}

	if err := tw.Close(); err != nil {
		return err
	}
	return gw.Close()
}

func copyRemoteFile(client *sftp.Client, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := client.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}
