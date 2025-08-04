package main

import (
	"fmt"
	"os"
	"os/user"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println(
			"Uso: ./go-laradockspx-install [*php-ver] [opts]\n",
			"php-ver(obrigatório): Versão do PHP. Ex.: 74\n",
			"opts: Parâmetros opcionais\n",
			"	--log: Ativa os logs das operações no container\n",
			"	--path={path}: Caminho do php.ini, caso não seja '/User/{user}/docker/laradock{php-ver}/php-fpm/php{major}.{minor}.ini'\n",
			"	--container={container}: Nome do container do php-fpm caso não seja 'laradock{php-ver}-php-fpm'",
		)
		os.Exit(1)
	}

	usr, err := user.Current()
	if err != nil {
		panic(err)
	}

	phpVer := os.Args[1]

	runner := CreateRunner(usr, phpVer)

	fmt.Println("Baixando php-spx no container")
	cmd := []string{
		"bash", "-c", `
		rm -rf ./php-spx && \
		git clone https://github.com/NoiseByNorthwest/php-spx.git && \
		cd php-spx && \
		git checkout release/latest && \
		phpize && \
		./configure && \
		make && \
		make install && \
		make test && \
		mkdir -p /tmp/spx && \
		chmod 777 /tmp/spx`,
	}
	runner.runDockerCommand(cmd)

	fmt.Println("Configurando php.ini")

	var phpIni string
	path, found := getArg("--path")
	if found {
		phpIni = path
	} else {
		phpIni = "/Users/" + usr.Username + "/docker/laradock" + phpVer + "/php-fpm/php" + string(phpVer[0]) + "." + string(phpVer[1]) + ".ini"
	}

	file, err := os.OpenFile(phpIni, os.O_APPEND|os.O_WRONLY, 0777)
	if err != nil {
		panic(err)
	}
	defer file.Close()

	_, err = file.Write([]byte(`
		extension=spx.so
		spx.http_enabled=1
		spx.http_key="dev"
		spx.http_ip_whitelist="*"
	`))

	if err != nil {
		panic(err)
	}

	fmt.Println("Limpando e reiniciando o container")
	cleanCmd := []string{"bash", "-c", "rm -rf ./php-spx"}
	runner.runDockerCommand(cleanCmd)

	runner.restart()

	fmt.Println("Instalado com sucesso. Adicione \"/?SPX_KEY=dev&SPX_UI_URI=/\" à url de um projeto para acessar o dashboard")
}

func getArg(name string) (string, bool) {
	for _, arg := range os.Args {
		if strings.HasPrefix(arg, name) {
			return strings.CutPrefix(arg, name+"=")
		}
	}
	return "", false
}
