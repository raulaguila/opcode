# Instalar o Opcode com Ollama, Keycloak e HTTPS

O instalador inclui util-linux para `prlimit`. Em instalações antigas, confira
`/usr/bin/prlimit` antes de atualizar. Cada verificação precisa funcionar numa
cópia limpa, sem histórico Git ou rede. Configure [arquivos protegidos e
exclusões](plugin-reliability.md) diretamente no servidor.

A autocorreção é opcional e começa desligada. Para habilitá-la por projeto,
configure [limites e verificações do host](operations.md#fila-limites-e-revisão)
no JSON privado do servidor, valide a configuração e reinicie o serviço.

O [instalador](../scripts/install_opcode.py) prepara um servidor Linux dedicado
para um operador. O ChatGPT e o Claude usam a mesma URL pública e a mesma
conta de operador, cada um com seu próprio cliente OAuth. O modelo roda no
Ollama da máquina. O Opcode executa as tarefas em worktrees isoladas.

Se quer delegar a partir do diretório no seu computador, use o
[plugin local](local-plugin.md). O restante deste guia é para a instalação dedicada.

## Antes de executar

- Use Debian 13 ou Ubuntu 24.04/26.04 com systemd, amd64 ou arm64, Python 3,
  privilégios administrativos e namespaces de usuário disponíveis. Reserve
  espaço para imagens, compilação, pesos do modelo e worktrees. O desempenho
  depende da memória e da GPU. Provisione os drivers da GPU separadamente.
- Escolha um servidor novo. O instalador gerencia pacotes APT, serviços, contas,
  o proxy, certificados, Docker e um banco PostgreSQL dedicado. A instalação
  verifica conflitos com arquivos e portas. Para integrar serviços que já
  existem, siga a [configuração manual](mcp-server.md).
- Aponte dois nomes DNS públicos para o host. Neste guia usamos
  `opcode.example.com` e `auth.example.com`. Publique registros AAAA somente
  quando o IPv6 também chegar ao servidor. Verifique o acesso do próprio
  servidor aos dois nomes, inclusive se estiver atrás de NAT.
- Encaminhe TCP **80** e **443** para a máquina. A porta 80 serve o desafio
  HTTP-01 do Let's Encrypt. A porta 443 atende ambos os nomes. Preserve o
  acesso SSH administrativo. O instalador não altera DNS, NAT nem firewall.
  Mantenha 4097, 11434, 18080 e o banco inacessíveis pela internet.
- Use o pacote ou um checkout confiável com os arquivos desta versão e mantenha-o
  disponível para manutenção. Confira os scripts antes de usar `sudo`.
  A instalação real aceita os termos do Let's Encrypt e usa o e-mail informado
  como contato ACME e no cadastro do operador.

## Transferir o pacote opcional

Para preparar um pacote em uma máquina Linux com Go, Make e GNU tar, execute
`make package-installer` no checkout. Para ARM64 acrescente `INSTALL_ARCH=arm64`
e troque `amd64` por `arm64` nos nomes abaixo. Envie o arquivo e o checksum
por um canal de confiança.

```sh
scp bin/opcode-server-linux-amd64.tar.gz* usuario@SERVIDOR:~/
```

No servidor, escolha uma pasta sem instalação anterior e confira a integridade.

```sh
sha256sum -c opcode-server-linux-amd64.tar.gz.sha256
tar -xzf opcode-server-linux-amd64.tar.gz
cd opcode-server
```

O instalador usa automaticamente o binário incluído. A instalação ainda precisa
de internet para obter pacotes, imagens e pesos. Com o checkout completo no
servidor, pode pular a transferência e compilar durante a instalação.

## 1. Conferir o plano

No servidor, dentro da pasta do pacote ou do checkout, substitua os nomes e o e-mail. Se necessário,
instale `git` e `python3` com APT antes de obter o projeto.

```sh
python3 scripts/install_opcode.py --dry-run \
  --domain opcode.example.com \
  --auth-domain auth.example.com \
  --email operador@example.com
```

Essa prévia valida a sintaxe e mostra a configuração prevista. Não instala
pacotes, gera credenciais ou testa conectividade. A verificação do host ocorre
na instalação real.

## 2. Instalar

```sh
sudo python3 scripts/install_opcode.py \
  --domain opcode.example.com \
  --auth-domain auth.example.com \
  --email operador@example.com \
  --model qwen2.5-coder:14b
```

O instalador segue esta ordem.

1. Verifica o host e a resolução DNS, instala dependências, cria as contas
   `opcode` e `opcode-ollama` e testa Bubblewrap sem privilégios. Em sistemas
   com AppArmor pode carregar o perfil específico do Bubblewrap fornecido pela
   distribuição. Se o teste continuar falhando, a instalação para.
2. Usa o binário empacotado ou compila o checkout no contêiner `golang:1.27-bookworm` com os fontes
   montados somente para leitura. Instala o binário nativo e o projeto Git
   `demo`, com uma verificação mínima de README. Para usar um binário Linux
   confiável já compilado para o host, acrescente `--binary /caminho/opcode`.
3. Baixa o [Ollama](https://github.com/ollama/ollama/releases/tag/v0.40.22)
   para a arquitetura local, verifica SHA256, ativa o [serviço](../deploy/mcp/ollama.service)
   e baixa o modelo. A API deve declarar suporte a ferramentas.
4. Inicia [Keycloak e PostgreSQL](../deploy/mcp/identity.yaml) pelo Docker
   Compose. Cria o realm `opcode`, o usuário `operator` e três clientes.
   Grava o UUID real em `oauth.subject` e mantém `publish` desligado.
5. Gera o certificado dos dois domínios via Certbot, instala o
   [proxy Nginx](../deploy/mcp/https.conf.in), a
   [renovação](../deploy/mcp/renew.sh) e o [serviço do Opcode](../deploy/mcp/opcode-mcp.service).
6. Valida serviços, suporte a ferramentas, descoberta OIDC, metadados MCP e
   recusa de solicitações sem credenciais. Uma conexão real nos dois chats
   ainda precisa ser autorizada pelo operador.

### Adicionar um projeto durante a instalação

Ao comando inicial, acrescente os três argumentos abaixo para clonar também
um repositório Git público de confiança. A URL deve ser HTTPS direta, sem
credenciais ou parâmetros. Escolha uma verificação presente no projeto.

```sh
--project meuapp \
--repo https://github.com/ORGANIZACAO/REPOSITORIO.git \
--check 'bash scripts/test.sh'
```

O projeto será instalado em `/srv/opcode/repos/meuapp`. A verificação tem
120 segundos e roda sem acesso à rede. Prepare as dependências de cada projeto
na máquina. Para projetos privados ou adicionais, configure o acesso Git da
conta de serviço, faça um clone dedicado e acrescente uma entrada em
`/etc/opcode/server.json` conforme o [guia dos projetos](mcp-server.md#1-preparar-o-servidor).
Reinicie `opcode-mcp` quando não houver tarefas em andamento.

## 3. Conferir o resultado

```sh
sudo python3 scripts/install_opcode.py --verify
sudo systemctl status opcode-mcp opcode-ollama nginx certbot.timer
curl -fsS https://opcode.example.com/.well-known/oauth-protected-resource/mcp | jq
curl -i https://opcode.example.com/mcp
```

Repita os dois comandos `curl` de fora da rede. Espere os metadados com
`resource` igual a `https://opcode.example.com/mcp` e, na chamada anônima,
HTTP 401 com `WWW-Authenticate`. Consulte também a configuração do emissor.

```sh
curl -fsS https://auth.example.com/realms/opcode/.well-known/openid-configuration \
  | jq '{issuer,authorization_endpoint,token_endpoint,introspection_endpoint}'
```

| Serviço | Escuta e função |
| --- | --- |
| Nginx | 80 para ACME e 443 para HTTPS público em dois domínios |
| Opcode | `https://127.0.0.1:4097` com Host e SNI do domínio público verificados pelo proxy |
| Ollama | `http://127.0.0.1:11434`, API local |
| Keycloak | `127.0.0.1:18080`, proxy limitado ao realm do Opcode, recursos de login e descoberta |
| PostgreSQL | Rede privada do Compose e volume `opcode-identity_data` |

O painel administrativo e o realm `master` ficam fora das rotas públicas do
Nginx. Restrinja o acesso ao Docker e ao servidor a administradores confiáveis.
O contêiner do banco usa armazenamento persistente. O serviço nativo preserva
a possibilidade de criar os namespaces usados pelo Bubblewrap.

## 4. Conectar ChatGPT e Claude

O endereço para **ambos** é `https://opcode.example.com/mcp`. A porta pública
é 443, sem sufixo na URL. Use OAuth com cliente previamente registrado.
Acesse apenas o valor necessário em um terminal privado. Não envie os valores
ao chat, ao Git, a logs ou a canais de suporte.

```sh
sudo jq -r '.operator_initial_password' /etc/opcode-install/credentials.json
sudo jq -r '."opcode-chatgpt"' /etc/opcode-install/credentials.json
sudo jq -r '."opcode-claude"' /etc/opcode-install/credentials.json
```

1. No [ChatGPT](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt),
   cadastre o servidor personalizado com `opcode-chatgpt` e seu segredo.
   Confira o retorno exato mostrado no cadastro. O retorno inicial é
   `https://chatgpt.com/connector_platform_oauth_redirect`. Se o ChatGPT
   informar um retorno específico, registre-o **antes de concluir o login**.
   Use o valor real completo no comando abaixo.
2. No [Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp),
   crie um conector remoto, escolha OAuth com cliente próprio e forneça
   `opcode-claude` e o segredo correspondente. O retorno configurado é
   `https://claude.ai/api/mcp/auth_callback`.
3. Entre como `operator` nos dois clientes. Na primeira autorização, troque
   a senha inicial e armazene a nova em um gerenciador. A senha inicial
   guardada no arquivo deixa de funcionar após a troca.
4. Verifique as 13 ferramentas e peça para listar os projetos e inspecionar
   `demo`. Faça uma edição de teste e revise a mesma tarefa pelo segundo
   cliente. Confira [os passos e os prompts](mcp-clients.md).

```sh
sudo python3 scripts/install_opcode.py --set-chatgpt-redirect \
  'https://chatgpt.com/connector/oauth/ID_FORNECIDO_PELO_CHATGPT'
```

Se já conhecer o retorno ao instalar, use `--chatgpt-redirect URL` no comando
inicial. O instalador aceita somente os [formatos de produção da OpenAI](https://developers.openai.com/plugins/build/auth).
O cliente `opcode-resource` pertence ao servidor e consulta a introspecção
via Basic. O escopo `opcode` inclui o recurso público e o identificador do
cliente de introspecção na audiência. A configuração preserva os escopos
padrão do [Keycloak](https://www.keycloak.org/docs/latest/server_admin/),
inclusive o identificador do usuário. Cada instalação atende um operador.

## 5. Retomar e manter

O instalador ativa `opcode-doctor.timer` após a verificação inicial.
A [operação do servidor](operations.md) cobre `sudo opcode server doctor`,
cadastro de projetos, backups, restauração, troca de credenciais, notificações
e atualização com reversão. O timer diário de manutenção é opcional.

Se uma etapa falhar, corrija a causa e retome na mesma pasta do pacote ou checkout.

```sh
sudo python3 scripts/install_opcode.py --resume
sudo journalctl -u opcode-mcp -u opcode-ollama -n 100
sudo docker compose -p opcode-identity \
  --env-file /etc/opcode-install/.env \
  -f /etc/opcode-install/compose.yaml ps
sudo certbot renew --dry-run
```

A retomada reaplica serviços e o proxy, confere os segredos e preserva o banco,
os clones existentes, as credenciais e os arquivos de projeto já configurados.
Ela pode baixar o modelo novamente. O instalador não atualiza automaticamente
binários já presentes nem reverte pacotes após uma falha. Programe manutenção
sem tarefas em curso. O hook do [Certbot](https://eff-certbot.readthedocs.io/en/stable/using.html)
renova as cópias do certificado, recarrega o Nginx e reinicia o Opcode quando
ativo. Uma reinicialização pode interromper tarefas.

| Local | Conteúdo |
| --- | --- |
| `/etc/opcode-install` | Configuração da instalação, Compose, senhas e segredos exclusivos do root |
| `/etc/opcode` | Configurações do modelo e do servidor, ambiente e cópias dos arquivos TLS |
| `/var/lib/opcode-ollama` | Dados do serviço e pesos do modelo |
| `/srv/opcode/repos` e `/srv/opcode/tasks` | Clones, worktrees, sessões e resultados |

Guarde backups protegidos das configurações, estado, objetos Git e PostgreSQL.
Antes de atualizar o host, siga a [migração do histórico](migration.md).
Confira arquivos de projeto `.approval` antes de restaurar backups antigos.
Os [backups atuais](operations.md) preservam esses arquivos e excluem os
tickets de publicação das tarefas.
O usuário local `opcode-bootstrap` do realm `master` é usado pela automação
para retomar o provisionamento e alterar o retorno do ChatGPT. Proteja sua
senha e a porta local. Uma rotação manual deve manter o arquivo de credenciais
sincronizado. Se remover o administrador de bootstrap, essas operações exigirão
uma conta administrativa substituta e ajuste do provisionamento.

### Diagnóstico

| Falha | Ação |
| --- | --- |
| Porta ocupada ou configuração existente | Use instalação manual em um host compartilhado. Preserve a instalação atual |
| Bubblewrap | Confira namespaces e o perfil do sistema. Mantenha o isolamento obrigatório |
| Emissão do certificado | Confira DNS A/AAAA, porta 80, NAT e o acesso externo aos dois hosts |
| HTTP 502 | Confira os serviços e os logs do Nginx, o certificado do backend e a saúde do banco |
| Erro no login ou HTTP 401 após login | Confira cliente, callback, segredo, usuário, escopo e audiência. Valide o relógio do servidor |
| Sem espaço ou modelo incompatível | Confira os pesos instalados, memória disponível e suporte a ferramentas |
| Teste da tarefa falhou | Leia `task_result` e confira se o comando existe e funciona offline |
