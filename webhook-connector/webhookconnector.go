package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println(
			"Uso: ./webhookconnector [*local-url] [opts]\n",
			"opts: Parâmetros optionais\n",
			"	--all: Envia todas as requisições já existentes no arquivo, senão envia apenas requisições recebidas a partir do início do script\n",
			"   --header=\"{data}\": Adiciona um header extra à requisição",
		)
		os.Exit(1)
	}

	all := false
	headers := make(map[string]string)
	for _, value := range os.Args {
		if value == "--all" {
			all = true
		}

		if strings.HasPrefix(value, "--header") {
			reg := regexp.MustCompile(`^--header=([^=]*)=(.*)$`)
			matches := reg.FindStringSubmatch(value)
			headers[string(matches[1])] = string(matches[2])
		}
	}

	webUrl := "https://backstage.digital/webhook/log/request-" + time.Now().Format("20060102") + ".txt"
	localUrl := os.Args[1]
	lines := 0

	for {
		lines = run(webUrl, localUrl, lines, all, headers)
		time.Sleep(5 * time.Second)
	}
}

func run(webUrl string, localUrl string, lines int, all bool, extraHeaders map[string]string) int {
	fmt.Println("Buscando...")
	response, err := http.Get(webUrl)
	if err != nil {
		fmt.Println(err)
		return lines
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		fmt.Println(err)
		return lines
	}

	if (len(os.Args) <= 2 || !all) && lines == 0 {
		return len(strings.Split(string(body), "\n"))
	}

	if lines > 0 {
		lines--
	}
	newBody := strings.Join(strings.Split(string(body), "\n")[lines:], "\n")
	reg := regexp.MustCompile(`\[\d{2}-\d{2}-\d{4}\s\d{2}:\d{2}:\d{2}\][\d\D]+?------`)
	toSend := reg.FindAllString(newBody, -1)

	regBody := regexp.MustCompile(`RAW:[\d\D]*?({.*})`)
	regHeaders := regexp.MustCompile(`HEADERS:[\d\D]*?({.*})`)
	for index, data := range toSend {
		fmt.Println("Enviando requisição: " + fmt.Sprint(index+1) + " / " + fmt.Sprint(len(toSend)))
		request, err := http.NewRequest("POST", localUrl, strings.NewReader(regBody.FindStringSubmatch(data)[1]))
		if err != nil {
			fmt.Println(err)
			return lines
		}

		var headers map[string]string
		err = json.Unmarshal([]byte(regHeaders.FindStringSubmatch(data)[1]), &headers)

		maps.Copy(headers, extraHeaders)

		if err != nil {
			fmt.Println(err)
			return lines
		}
		for key, value := range headers {
			request.Header.Add(key, value)
		}

		client := http.Client{}
		resp, err := client.Do(request)
		if err != nil {
			fmt.Println(err)
			return lines
		}

		fmt.Println("Resposta: " + resp.Status)
	}

	return len(strings.Split(string(body), "\n"))
}
