package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/user"
	"time"

	"slices"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

func CreateRunner(usr *user.User, phpVer string) runner {
	apiClient, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		panic(err)
	}
	defer apiClient.Close()

	containers, err := apiClient.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		panic(err)
	}

	var contId string
	var containerName string
	name, found := getArg("--container")
	if found {
		containerName = name
	} else {
		containerName = "laradock" + phpVer + "-php-fpm"
	}
	for _, ctr := range containers {
		if ctr.State == container.StateRunning && ctr.Image == containerName {
			fmt.Println("Container " + ctr.Image + " encontrado")
			contId = ctr.ID
			break
		}
	}
	if contId == "" {
		panic("Container " + containerName + " não encontrado")
	}

	return runner{docker: apiClient, contId: contId}
}

type runner struct {
	docker *client.Client
	contId string
}

func (run *runner) runDockerCommand(cmd []string) {
	exec, err := run.docker.ContainerExecCreate(context.TODO(), run.contId, container.ExecOptions{
		AttachStdout: true,
		AttachStderr: true,
		WorkingDir:   "/var/www",
		Cmd:          cmd,
	})
	if err != nil {
		panic(err)
	}

	resp, err := run.docker.ContainerExecAttach(context.TODO(), exec.ID, container.ExecStartOptions{})
	if err != nil {
		panic(err)
	}
	defer resp.Close()

	out, err := io.ReadAll(resp.Reader)
	if err != nil {
		panic(err)
	}

	if slices.Contains(os.Args, "--log") {
		os.Mkdir("./logs", 0777)
		file, err := os.OpenFile("./logs/"+fmt.Sprint(time.Now().Unix())+".txt", os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0777)
		if err != nil {
			panic(err)
		}
		file.Write(out)
	}
}

func (run *runner) restart() {
	err := run.docker.ContainerRestart(context.TODO(), run.contId, container.StopOptions{})
	if err != nil {
		panic(err)
	}
}
