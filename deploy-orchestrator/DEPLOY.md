# Deploy Orchestrator

Ferramenta de linha de comando para orquestrar deploys de múltiplas aplicações
(server, front-ends, etc.) para diferentes hosts, com suporte a build local, execução
de comandos remotos via SSH, cópia de arquivos/diretórios, links simbólicos de pastas
compartilhadas (`shared`) e rollback para releases anteriores.

O comportamento da aplicação é definido inteiramente por dois arquivos YAML na mesma 
pasta de execução do binário: [deploy.yaml](deploy.yaml) e [ssh.yaml](ssh.yaml).

## Índice

- [Deploy Orchestrator](#deploy-orchestrator)
  - [Índice](#índice)
  - [Como funciona](#como-funciona)
  - [Executando](#executando)
  - [Flags de linha de comando](#flags-de-linha-de-comando)
  - [Configurando o `deploy.yaml`](#configurando-o-deployyaml)
    - [`hosts`](#hosts)
    - [`tasks`](#tasks)
    - [`steps` e `after`](#steps-e-after)
    - [`shared`](#shared)
    - [Variável `{{env}}`](#variável-env)
  - [Configurando o `ssh.yaml`](#configurando-o-sshyaml)
  - [Rollback](#rollback)
  - [Cache local de repositórios](#cache-local-de-repositórios)

## Como funciona

1. Ao iniciar, a aplicação lê `deploy.yaml` (e, se existir, `ssh.yaml`) na pasta atual.
2. É exibido ao usuário um menu para escolher **um host** de destino e **uma ou mais tasks**
   (aplicações) a serem executadas.
3. Para o host escolhido, a ferramenta faz um `git worktree` do commit mais recente da
   branch configurada, em um cache local (`/tmp/deploy-orchestrator`).
4. Para cada task selecionada (em paralelo), a ferramenta executa os `steps` configurados:
   comandos locais (build, npm install, etc.), comandos remotos via SSH (composer,
   migrations, artisan, etc.) e cópias de arquivos/diretórios do worktree local para o
   servidor remoto via SFTP/tar.
5. Se todas as tasks concluírem com sucesso os `steps`, os links simbólicos de release
   (`release-path` -> `deploy-path/<sha>`) são criados/atualizados no servidor.
6. Por fim, os passos de `after` são executados (agora já apontando para o `release-path`,
   ou seja, para o novo release "no ar").

## Executando

A partir da raiz do repositório (onde estão `deploy-orchestrator`, `deploy.yaml` e `ssh.yaml`):

```bash
./deploy-orchestrator [flags]
```

## Flags de linha de comando

| Flag         | Descrição                                                                          |
|--------------|------------------------------------------------------------------------------------|
| `--clear`    | Limpa o cache local de repositórios (`/tmp/deploy-orchestrator/`) e encerra.       |
| `-v`         | Ativa o log verboso (exibe o output completo de cada comando executado).           |
| `--rollback` | Em vez de fazer um novo deploy, executa um rollback (ver [Rollback](#rollback)).   |

## Configurando o `deploy.yaml`

O `deploy.yaml` tem duas seções principais: `hosts` e `tasks`.

### `hosts`

Cada chave em `hosts` é o **nome do host** (aparece no menu de seleção). Exemplo:

```yaml
hosts:
    homologation:
        release-path: /home/test/data
        deploy-path: /home/test/data/deploy
        local-path: /Users/user/projects/project
        branch: homologation
        env: hml
```

| Campo          | Obrigatório | Descrição                                                                                                                                                  |
|----------------|:-----------:|------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `release-path` | sim         | Diretório remoto "raiz" onde os links simbólicos de release ficam expostos (o que a aplicação/servidor web efetivamente usa em produção).                  |
| `deploy-path`  | sim         | Diretório remoto "raiz" onde os releases são de fato armazenados. Cada deploy cria uma subpasta `deploy-path/<sha-do-commit>`                              |
| `local-path`   | sim         | Caminho local (na máquina que roda a ferramenta) do repositório a ser clonado/atualizado para este host.                                                   |
| `branch`       | sim         | Branch cujo commit mais recente (`origin/<branch>`) será usado no deploy.                                                                                  |
| `env`          | não         | Valor usado para substituir o placeholder `{{env}}` nos comandos das tasks (ex.: `hml`, `prod`).                                                           |
| `ssh`          | não*        | Credenciais SSH do host. Pode ser definido diretamente aqui **ou** em [`ssh.yaml`](#configurando-o-sshyaml) (recomendado, para não versionar segredos).    |

> **Atenção:** evite versionar senhas/chaves diretamente no `deploy.yaml`. Prefira colocar
> as credenciais em `ssh.yaml` (arquivo que deve ficar fora do controle de versão) —
> veja a seção [Configurando o `ssh.yaml`](#configurando-o-sshyaml).

### `tasks`

Cada chave em `tasks` é o **nome da task** (aparece no menu de seleção, permite múltipla
escolha). Uma task representa uma aplicação/parte do sistema que será enviada ao servidor
(ex.: `server`, `display`, `totem`, `client`, etc.).

```yaml
tasks:
    server:
        release-path: /application
        deploy-path: /application
        local-path: /server
        shared:
            - from: /storage
              to: /storage
            - from: /.env
              to: /.env
        steps:
            - copy:
                from: .
                to: .
            - command: composer install --no-dev --optimize-autoloader
              target: remote
              description: Instalando dependencias
        after:
            - command: php artisan storage:link
              target: remote
              description: Criando link simbólico de armazenamento
```

| Campo          | Obrigatório | Descrição                                                                                                                                                      |
|----------------|:-----------:|----------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `release-path` | não         | Subcaminho anexado ao `release-path` do host para esta task específica (ex.: `/application`). Usado para montar o link simbólico final.                        |
| `deploy-path`  | não         | Subcaminho anexado ao `deploy-path` do host para esta task específica. É onde os `steps` de deploy remoto/cópia realmente escrevem os arquivos.                |
| `local-path`   | não         | Subcaminho anexado à raiz do worktree local clonado (ex.: `/server`, `/display`). Usado como diretório base para comandos `target: local` e origem das cópias. |
| `shared`       | não         | Lista de pastas/arquivos "compartilhados" entre releases (ver [`shared`](#shared)).                                                                            |
| `steps`        | sim         | Lista ordenada de passos executados durante o deploy (build, install, migrations, cópia de arquivos). Ver [`steps` e `after`](#steps-e-after).                 |
| `after`        | não         | Lista de passos executados **depois** que o link simbólico do release já foi criado/atualizado (ou seja, rodam já apontando para o `release-path`).            |

### `steps` e `after`

Cada item de `steps`/`after` é um dos dois tipos abaixo (mutuamente exclusivos dentro do
mesmo item):

**1. Comando (`command`)**

```yaml
- command: php artisan migrate
  target: remote
  description: Rodando migrations
```

| Campo         | Descrição                                                                                                    |
|---------------|----------------------------------------------------------------------------------------------------------------|
| `command`     | Comando de shell a ser executado (`sh -xc "<command>"`). Suporta o placeholder `{{env}}` (ver [abaixo](#variável-env)). |
| `target`      | `local` executa na máquina que roda a ferramenta (dentro de `local-path` do worktree clonado); `remote` executa via SSH no servidor (dentro de `deploy-path`, ou `release-path` quando dentro de `after`). |
| `description` | Texto exibido no log/interface enquanto o passo roda.                                                                 |

**2. Cópia (`copy`)**

```yaml
- copy:
    from: /dist
    to: .
```

| Campo  | Descrição                                                                                                    |
|--------|------------------------------------------------------------------------------------------------------------------|
| `from` | Caminho de origem, relativo ao `local-path` da task (no worktree local clonado). Use `.` para copiar a partir da raiz da task. |
| `to`   | Caminho de destino, relativo ao `deploy-path` da task no servidor remoto. Use `.` para copiar para a raiz do deploy da task. |

A cópia funciona tanto para arquivos (via SFTP) quanto para diretórios inteiros
(compactados em `tar.gz` localmente e extraídos remotamente via SSH). Após cada `copy`,
os vínculos de `shared` da task (se houver) são recriados automaticamente.

> Passos são executados **em ordem** dentro de cada task, e as tasks selecionadas rodam
> **em paralelo** entre si.

### `shared`

Permite manter arquivos/pastas persistentes entre releases (ex.: `storage/`, `.env`),
que não fazem parte do código versionado e não devem ser recriados a cada deploy.

```yaml
shared:
    - from: /storage
      to: /storage
    - from: /.env
      to: /.env
```

| Campo  | Descrição                                                                                                   |
|--------|------------------------------------------------------------------------------------------------------------------|
| `from` | Caminho relativo dentro da pasta `shared` do host (`deploy-path-do-host/shared/deploy-path-da-task/`), onde o conteúdo real é armazenado de forma persistente. |
| `to`   | Caminho relativo dentro do `deploy-path` da task no release atual, onde será criado um link simbólico apontando para `from`. |

Na primeira vez que um `shared` é usado (ainda não existe em `deploy-path-do-host/shared/deploy-path-da-task/`),
a ferramenta copia o conteúdo inicial a partir do worktree local (mesmo caminho relativo
usado em `to`) para popular a pasta compartilhada.

### Variável `{{env}}`

Nos campos `command` de `steps`/`after`, o placeholder `{{env}}` é substituído pelo valor
de `env` definido no host selecionado (ex.: `hml`, `prod`). Útil para builds diferentes por
ambiente:

```yaml
- command: npm run build:{{env}}
  target: local
  description: Build
```

## Configurando o `ssh.yaml`

Arquivo opcional, usado para manter as credenciais SSH separadas do `deploy.yaml`.

```yaml
hosts:
    homologation:
        address: localhost
        port: 2222
        user: test
        password: test123
    production:
        address: 203.0.113.10
        port: 22
        user: deploy
        key: ~/.ssh/id_ed25519
        passphrase: minha-senha # apenas se a chave for criptografada
```

| Campo        | Obrigatório | Descrição                                                                 |
|--------------|:-----------:|-------------------------------------------------------------------------|
| `address`    | sim         | Endereço/IP do servidor SSH.                                            |
| `port`       | não         | Porta SSH (padrão usual: `22`).                                         |
| `user`       | sim         | Usuário SSH.                                                             |
| `password`   | não*        | Senha para autenticação SSH.                                             |
| `key`        | não*        | Caminho da chave privada SSH (aceita `~/`, ex.: `~/.ssh/id_ed25519`).    |
| `passphrase` | não         | Passphrase da chave privada, se ela for criptografada.                   |

`*` — é necessário informar `key`, `password` ou ambos. Se os dois forem informados, a
autenticação por chave é tentada primeiro e a senha é usada como alternativa.

Cada entrada em `ssh.yaml` deve usar o **mesmo nome de host** presente em `deploy.yaml`
(`hosts.<nome>`); o conteúdo de `ssh.yaml` é mesclado no `HostConfig` correspondente ao
carregar a configuração. Se `ssh.yaml` não existir, a aplicação simplesmente ignora essa
etapa (o campo `ssh` embutido no `deploy.yaml`, se existir, continua valendo).

> Observação: a conexão SSH atual usa `ssh.InsecureIgnoreHostKey()`, ou seja, não valida
> a chave do host remoto (`known_hosts`). Use isso apenas em ambientes de rede confiáveis.

## Rollback

Ao rodar com `--rollback`:

1. Você escolhe o host e as tasks normalmente (mesmo menu do deploy).
2. A ferramenta lista, as pastas de release já existentes em `deploy-path` do
   host (ordenadas da mais recente para a mais antiga, por data de modificação).
3. Você escolhe qual release (commit sha) deseja restaurar.
4. Os links simbólicos (`release-path` -> `deploy-path/<sha-escolhido>`) são recriados
   apontando para o release selecionado.
5. Os passos de `after` de cada task são executados novamente (contra o release restaurado).

> O rollback **não** executa novamente os `steps` (build/install/migrations/cópia) nem
> recria vínculos de `shared` — ele apenas reaponta os symlinks para um release já
> existente no servidor e roda o `after`.

## Cache local de repositórios

A ferramenta mantém um cache de worktrees git em `/tmp/deploy-orchestrator/<sha>` para
evitar clonar repetidamente o mesmo commit. Use `./deploy-orchestrator --clear` para limpar
esse cache.
