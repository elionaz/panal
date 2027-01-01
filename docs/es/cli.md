# Referencia de la CLI

[English](../cli.md) · **Español**

```sh
go build -o panal ./cmd/panal
panal help            # también -h / --help
panal version         # también --version: "panal 0.1.0 (abc1234)"; "dev" en builds locales
```

Un solo binario hace de CLI, de daemon (`panal daemon`) y de callback para los hooks de los
agentes (`panal notify`). El ejecutable de la app (`panal.app/Contents/MacOS/panal`)
también implementa `daemon`, `notify` y `version`, así que la app no depende de la CLI. Las releases
incluyen además la CLI dentro de la app, en `panal.app/Contents/Helpers/panal` (Homebrew la
enlaza en el `PATH`).

Reglas generales:

- Cualquier comando que hable con el daemon lo **arranca si no está corriendo** (desacoplado, con la
  salida en `daemon.log`), salvo `stop`, `notify` y los comandos lanzados dentro de una sesión que
  solo tienen `$PANAL_SOCK` (ver [Qué daemon usa un comando](#qué-daemon-usa-un-comando)).
- Los flags pueden ir antes o después de los argumentos (`panal diff abc123 --stat`) y se
  aceptan con uno o dos guiones (`-force` / `--force`).
- Donde se pide un proyecto puedes usar su id o su nombre.
- Los ids de proyectos y sesiones son 8 caracteres hexadecimales. El id de un worktree es el de la
  sesión que lo creó.
- Si algo falla, el comando imprime `panal: <error>` y sale con 1.
- La salida de la CLI y los mensajes de error del daemon están en inglés, sea cual sea
  `ui.language` (ver [configuration.md](configuration.md#idioma)).

## Daemon

### `panal daemon [--detach] [--idle D]`

Ejecuta el daemon en primer plano (log a stderr) hasta recibir SIGTERM/SIGINT o una petición de
apagado.

| flag | |
|---|---|
| `--detach` | lo arranca en segundo plano (log en `daemon.log`) y vuelve cuando el socket responde; si ya corre, lo dice y sale con 0 |
| `--idle D` | timeout de inactividad de la heurística (duración de Go: `3s`, `1500ms`…); por defecto 3 s. Un perfil puede sobrescribirlo con `idle_seconds` |

### `panal stop [--force]`

Pide al daemon que se apague y espera (hasta 10 s) a que el socket desaparezca; imprime
`daemon stopped`. Nunca arranca un daemon.

- Sin `--force` **se niega** (sale con 1) si hay sesiones que no han terminado: el error lista
  esas sesiones (`<id> (<perfil>)`) y sugiere `--force`. Las sesiones `exited` no cuentan.
- `--force` mata las sesiones vivas y apaga el daemon. No se pierden: el daemon siguiente las
  restaura como `suspended` (ver [`resume`](#panal-resume-sessionid--all)). Las sesiones
  `suspended` tampoco cuentan como vivas.

La comprobación la hace el propio daemon, así que también protege de scripts o clientes antiguos.
Cada petición (aceptada o rechazada) queda en `daemon.log` con el proceso que la hizo (ver
[architecture.md](architecture.md#seguridad-y-apagado)).

## Proyectos

| comando | |
|---|---|
| `panal project add <dir> [--name N]` | registra una carpeta (rutas relativas se resuelven desde tu directorio actual). Imprime `<id>  <nombre>  <ruta>`. El nombre por defecto es el de la carpeta. Si la carpeta ya estaba registrada devuelve el proyecto existente |
| `panal project clone <owner/repo\|url> [dir] [--name N]` | clona un repositorio en `<dir>/<nombre del repositorio>` (`dir` es por defecto el directorio actual) y lo registra. `owner/repo` es un repositorio de GitHub; sirve cualquier URL de git (https, ssh, `git@host:ruta`). git nunca pregunta: usa tus credenciales guardadas o tus llaves ssh, y falla en lugar de pedirlas. El destino no debe existir o debe estar vacío. Imprime `<id>  <nombre>  <ruta>` |
| `panal project new <nombre> [dir] [--github [--public]]` | convierte `<dir>/<nombre>` (`dir` es por defecto el directorio actual) en un repositorio git nuevo en `main`, con un README y un primer commit, y lo registra. `--github` además crea el repositorio en GitHub con `gh` (privado salvo `--public`), lo agrega como `origin` y hace push; si eso falla, el proyecto local queda y el error dice por qué. Imprime `<id>  <nombre>  <ruta>` |
| `panal project list [--json]` (o `ls`) | tabla `ID NAME PATH ADDED` (`--json`: los proyectos en JSON) |
| `panal project rm <id>` (o `remove`) | quita el proyecto de la lista (no borra archivos) |
| `panal project set <id\|nombre> [--name N] [--color C\|auto] [--icon E\|none] [--messages auto\|manual\|default] [--auto-approve-bots on\|off] [--review auto\|off\|default] [--review-agent P\|session\|default] [--review-model M\|agent\|default] [--review-rounds N\|default] [--review-merge on\|off\|default] [--learnings approve\|auto\|off\|default] [--review-fix off\|ask\|auto\|default] [--review-fix-agent P\|author\|default] [--review-block on\|off\|default]` | renombra el proyecto o cambia su insignia en la barra lateral. Colores: `blue`, `teal`, `green`, `amber`, `orange`, `red`, `pink`, `purple`; `auto` elige uno a partir del id del proyecto. `--icon` pone un emoji en lugar de las iniciales; `none` vuelve a las iniciales. `--messages auto\|manual\|default` define cómo viajan los mensajes entre sus sesiones (ver [messages.md](messages.md#automático-o-manual-por-proyecto)). `--auto-approve-bots on` deja que Grok Bot abra agentes en worktrees nuevos del proyecto sin preguntarte (ver [configuration.md](configuration.md#grok-bot)). `--review auto` hace que otro agente (`--review-agent`, por defecto el de la sesión; `--review-model`, por defecto el del agente) revise cada pull request abierto de sus sesiones y otra vez después de cada push, hasta `--review-rounds` (3 por defecto); `--review-merge on` mergea uno que el revisor aprobó cuando sus checks pasan; `--review-fix` dice qué pasa con los cambios pedidos en un pull request en el que no trabaja ninguna sesión (ver [worktrees.md](worktrees.md#corregir-pull-requests-en-los-que-no-trabaja-ninguna-sesión)); `--review-block on` mergea solo lo que aprobó el revisor y pone su commit status `panal/review` (ver [worktrees.md](worktrees.md#bloquear-merges-sin-la-aprobación-del-revisor)); `default` devuelve un ajuste del revisor al general (ver [worktrees.md](worktrees.md#revisiones-automáticas)). Las ventanas abiertas se actualizan al instante. Imprime `<id>  <nombre>  <color>  <icono>  messages <modo>  bots ask\|auto-approve  review …` |

## Perfiles (agentes)

| comando | |
|---|---|
| `panal profiles [--json]` (o `profiles list` / `ls`) | perfiles efectivos (catálogo + `profiles.yaml`), en el orden del menú (`--json`: en JSON) |
| `panal profiles scan` | vuelve a leer el `PATH` del shell de login, detecta de nuevo los agentes instalados y los lista |
| `panal models [--refresh] [--json] <perfil>` | los modelos que ofrece el agente, preguntados al propio agente (`id` y nombre; se guardan 10 minutos, `--refresh` vuelve a preguntar); un agente sin lista acepta cualquier nombre. Ver [configuration.md](configuration.md#modelos) |

Columnas: `ID NAME ENABLED INSTALLED SOURCE STATUS CMD`. `INSTALLED` es la ruta del ejecutable,
`-` si no se encontró, o `error: …` si la entrada de `profiles.yaml` es inválida. `SOURCE` es
`catalog`, `override` (del catálogo con cambios tuyos) o `custom`. Ver
[configuration.md](configuration.md).

## Sesiones

### `panal spawn [flags] <proyecto> <perfil>`

Lanza una sesión e imprime su id. En modo worktree imprime `<id>  <rama>  <carpeta>`.

| flag | |
|---|---|
| `--cols C`, `--rows R` | tamaño inicial (por defecto el de tu terminal, o 80×24) |
| `--worktree` | crea un worktree de git nuevo con su propia rama |
| `--branch B` | rama para `--worktree` (por defecto `agent/<perfil>-<4 primeros del id>`) |
| `--base X` | rama o commit base para `--worktree` (por defecto la rama actual del proyecto) |
| `--in-worktree ID` | lanza la sesión en un worktree de panal que ya existe (p. ej. un huérfano) |
| `--trust-setup` | confía en el setup de worktrees del repositorio (`.panal.yaml`) y lo corre |
| `--no-setup` | crea el worktree sin correr su setup (los archivos se copian igual) |
| `--prompt TEXTO` | la primera tarea del agente. Claude Code y codex la reciben como su primer prompt; a los demás agentes, cuando esperan entrada, se les pide leerla de un archivo. No para shells |
| `--prompt-file F` | lo mismo, leído de un archivo (`-`: stdin) |
| `--model M` | el modelo del agente (`panal models <perfil>` los lista; por defecto, el del agente); se conserva al reanudar la sesión |
| `--json` | imprime la sesión nueva en JSON |

`--branch`, `--base`, `--trust-setup` y `--no-setup` requieren `--worktree`. Un setup en el que aún
no confías hace fallar `--worktree` con `setup_untrusted` (ver
[worktrees.md](worktrees.md#preparar-los-worktrees-nuevos)). Falla si el perfil no existe, tiene un error o su
comando no está instalado (el mensaje incluye la pista de instalación del catálogo). Ver
[worktrees.md](worktrees.md).

Si lo corre Grok Bot, la sesión no arranca hasta que la apruebes (ver
[Grok Bot](configuration.md#grok-bot)): el comando espera hasta 10 minutos y lo avisa por stderr.

### `panal ls [--json]`

`--json`: las sesiones en JSON (lo que recibe la app).

Tabla con `ID NAME PROJECT PROFILE STATE ATTENTION PID SIZE AGE TURN GIT ACTIVITY CWD`:

- `NAME`: el nombre puesto con `rename` (o en la app), `-` si no tiene.
- `STATE`: `running`, `waiting_input`, `idle`, `exited(<código>)` o `suspended[<modo>]`
  (restaurada tras un reinicio del daemon; `<modo>` es cómo la relanzaría `resume`: `agent`, `args`
  o `fresh`, seguido de `!<errorCode>` si el último intento falló).
- `ATTENTION`: `permission`, `question`, `done`, `error` o `-`; con `*` si no se ha visto.
- `TURN`: cronómetro del turno en curso (`4m12s`) o duración del último (`=6m0s`).
- `GIT`: rama, `±N` archivos cambiados y `↑N` commits por delante de la base.
- `ACTIVITY`: `[hook|output] <línea de actividad>`, con `(estado N%)` si hay progreso y el prefijo
  `STALLED` si el turno parece trabado.

### `panal tail [-n N] <sessionId>`

Últimas `N` líneas (por defecto 8, máximo 200) de la salida en texto plano, sin secuencias ANSI.

### `panal attach <sessionId>`

Conecta tu terminal a la sesión: primero repinta el scrollback y después sigue en vivo. Reenvía los
cambios de tamaño de la ventana. **Ctrl-\\** se desacopla; la sesión sigue viva. Sobre una sesión
`suspended` muestra el scrollback guardado y espera; si mientras tanto se reanuda, termina con
`[daemon: session resumed; reattach]` (vuelve a ejecutar `attach`).

### `panal kill <sessionId>`

Termina la sesión (SIGHUP + SIGTERM al grupo de procesos, SIGKILL a los 2 s) e imprime
`<id> <estado>`. Sobre una sesión que ya terminó, la **quita de la lista**; sobre una `suspended`,
la descarta. Nunca borra su worktree. Una sesión matada no se restaura tras reiniciar el daemon.

### `panal rename <sessionId> <nombre>`

Pone un nombre a la sesión (se ve en la barra lateral de la app, las cabeceras de los paneles, la
vista general y las notificaciones, que dicen `<proyecto> · <nombre>`) e imprime `<id> <nombre>`.
Las palabras restantes se unen con espacios (`panal rename ab12 servidor api`); usa `--` antes
de un nombre que empiece por `-`. `--reset` (o dejar el nombre vacío en la app) vuelve al nombre del
perfil. Los nombres se recortan, tienen como mucho 80 caracteres y sobreviven a los reinicios del
daemon y a las reanudaciones (RPC `session.rename`).

### `panal resume <sessionId>|--all`

Relanza sesiones `suspended` (restauradas tras un reinicio del daemon) en la misma carpeta o
worktree, con su scrollback guardado seguido de una línea `── sesión restaurada · <hora> ──`.
Claude Code y codex continúan la misma conversación (`--resume <session_id>` /
`codex resume <thread-id>`), los demás perfiles usan sus `resume_args` si los tienen y una shell
vuelve sin nada en marcha. Imprime `<id> <estado> pid <pid>`; con `--all`, los fallos van a stderr
(`<id>: <error>`) y el código de salida es 1. Ver
[architecture.md](architecture.md#persistencia-y-reanudación).

### `panal discard <sessionId>|--all`

Olvida sesiones `suspended`: salen de la lista y se borran su registro y su scrollback guardado
(su worktree, si lo hay, queda como huérfano). Una sesión de agente descartada así pasa antes al
[historial](#panal-history---project-p--n-n-palabras).

### `panal history [--project P] [-n N] [palabras…]`

Busca en las sesiones de agente que ya terminaron (ver
[configuration.md](configuration.md#sesiones-pasadas)): cada palabra debe aparecer en alguna parte de
la sesión (su nombre, agente, proyecto, ramas, prompts o texto de terminal), sin distinguir
mayúsculas. Sin palabras lista las últimas. Imprime una fila por sesión (id, fin, proyecto, agente,
nombre, rama) y debajo las líneas que coinciden. `-n` limita las filas (20 por defecto).

- `panal history show [--text] <id>`: los datos y los prompts de la sesión; `--text` imprime además
  el texto de su terminal.
- `panal history resume <id>`: una sesión nueva que continúa la conversación del agente en la
  misma carpeta (`--resume` de Claude Code, `codex resume`). Hace falta el id de la conversación
  (lo informan los agentes con hooks), el proyecto y la carpeta.
- `panal history rm <id>`: la borra del historial.

### `panal ack <sessionId>`

Marca la atención de la sesión como vista (lo mismo que seleccionarla en la app).

### `panal usage [--refresh]`

Lo que los agentes informaron de su uso: los límites del plan de cada cuenta (los bloques de 5 horas
y semanal de Claude, con cuándo se reinicia cada uno; se guardan aunque ya no quede ninguna sesión
del agente) y el contexto y costo de cada sesión. `--refresh` vuelve a leer antes los archivos de
codex, como ⟳ en la barra lateral. Ver
[configuration.md](configuration.md#uso-y-límites-del-plan).

### `panal config export [-o ARCHIVO]` · `panal config import [--mode merge|replace] [--path <proyecto>=<carpeta>]... [--dry-run] [--yes] ARCHIVO`

Lleva la configuración a otra computadora: ajustes, agentes, instrucciones, proyectos y los
aprendizajes del revisor (sin sesiones, historial ni credenciales). `export` escribe el archivo JSON
(a la salida estándar sin `-o`). `import` muestra qué agregaría, cambiaría y quitaría cada parte y
dónde encontró cada proyecto (mismo remote, misma carpeta bajo `~`, o la carpeta dada con `--path`,
por el nombre o id del proyecto en el archivo), pregunta combinar (lo predeterminado) o reemplazar
en una terminal, y aplica tras un backup. `--dry-run` solo muestra; `--yes` aplica sin preguntar
(necesario sin terminal). Ver
[configuration.md](configuration.md#llevar-tu-configuración-a-otra-computadora).

### `panal hermes connect|disconnect|status`

Agrega los hooks de panal al `config.yaml` de Hermes Agent (`connect`; de nuevo para
actualizarlos), los quita (`disconnect`) o dice si están (`status`). Lo mismo que **Ajustes →
Agentes → Hermes Agent**; ver [configuration.md](configuration.md#hermes-agent).

### `panal launch [list] [--json]`, `panal launch approve|reject <id>`

Las sesiones que Grok Bot pidió y esperan tu aprobación (`ID FROM PROJECT AGENT WHERE EXPIRES TASK`),
y la respuesta a una de ellas. La app pregunta lo mismo en un diálogo. Ver
[configuration.md](configuration.md#grok-bot).

### `panal grokbot skill`, `panal grokbot install-prompt`

`skill` imprime la skill que le enseña a Grok Bot a usar panal; `install-prompt`, lo que hay que
decirle a Grok Bot una vez para que la guarde. Ninguno necesita el daemon.

## Mensajes

Mensajes entre las sesiones de un proyecto; ver [messages.md](messages.md).

| comando | |
|---|---|
| `panal msg peers [--session ID]` | las otras sesiones de este proyecto (fuera de una sesión: las de `--session`) |
| `panal msg send [--project ID] <a> <texto…>` | a un id de sesión, un nombre o `all`; con el texto `-` lee stdin |
| `panal msg read` | tus mensajes nuevos (solo dentro de una sesión); los marca como entregados |
| `panal msg list [--pending] [--session ID \| --project ID]` | historial de mensajes (una sesión solo ve los suyos) |
| `panal wait <sessionId> [--timeout 30m]` | hasta que la sesión quede inactiva, esperando input o terminada; código de salida 2 si se agota el tiempo |
| `panal instructions [<proyecto>]` | las instrucciones que recibe al empezar una sesión del proyecto (dentro de una sesión: su proyecto; sin proyecto: los temas de todos los proyectos); ver [configuration.md](configuration.md#instrucciones-para-los-agentes) |
| `panal instructions list [<proyecto>]` | los temas de instrucciones: nombre, título, carga, proyectos, activo, tamaño |
| `panal instructions show <tema>` | el texto de un tema (lo que corre un agente para un tema bajo demanda) |
| `panal handoff [--worktree] [--keep] [--note ARCHIVO\|-] <sessionId> <perfil>` | continúa el trabajo de una sesión con otro agente (o con el mismo en un worktree nuevo): un resumen armado (o `--note`) como su primer mensaje; la sesión se cierra salvo con `--keep`. `--into <sessionId>` se lo pasa a una sesión viva en su lugar; `--print <sessionId>` muestra el resumen. Ver [worktrees.md](worktrees.md#continuar-con-otro-agente) |
| `panal review start [--agent P] [--model M] <sessionId>` | otro agente (`--agent`, por defecto el de la sesión; `--model`, por defecto el del agente) revisa el pull request abierto de la sesión en un worktree nuevo; ver [worktrees.md](worktrees.md#revisión-por-otro-agente) |
| `panal review submit --verdict approve\|changes --summary TEXTO\|--summary-file A [--finding T]... [--learning T]...` | el veredicto del revisor (solo dentro de una sesión revisora): se publica en el pull request y los hallazgos van a la sesión que trabajó en él |
| `panal review list [--json] [proyecto]` | las últimas revisiones: PR, ronda, estado, commit, agente |
| `panal review require <proyecto>` | hace de `panal/review` un check obligatorio de la rama principal del proyecto en GitHub (se agrega a su protección, sin tocar los otros checks), así GitHub rechaza mergear lo que el revisor no aprobó, desde cualquier lado. La rama ya tiene que estar protegida; necesita acceso de admin. Ver [worktrees.md](worktrees.md#bloquear-merges-sin-la-aprobación-del-revisor) |
| `panal review fix [--agent P] <proyecto> <número>` | una sesión nueva hace los cambios que pidió la última revisión de un pull request en el que no trabaja ninguna sesión, en su rama, y los sube |
| `panal review defaults [--auto on\|off] [--agent P\|session] [--model M\|default] [--rounds N] [--merge on\|off] [--learnings approve\|auto\|off] [--fix off\|ask\|auto] [--fix-agent P\|author] [--block on\|off]` | muestra o cambia los ajustes generales del revisor (`settings.yaml` `review:`), que siguen todos los proyectos salvo que definan los suyos |
| `panal role list [--json] <proyecto>` | los roles del proyecto (su `.panal.yaml`), si tienen confianza, y sus corridas recientes; ver [roles.md](roles.md) |
| `panal role trust <proyecto>` | confiar en los roles que hay ahora en el `.panal.yaml` del proyecto (corren; cualquier cambio vuelve a preguntar) |
| `panal role retry <proyecto> <número> <rol>` | un rol vuelve a correr en un pull request donde se rindió |
| `panal role done --summary TEXTO [--learning TEXTO]... [--topic git\|code]` | el último paso de un rol, dentro de la sesión que lo hace: su resumen y las reglas para la próxima |
| `panal learnings [list] [--all] [--json] [proyecto]` | los aprendizajes que propusieron los revisores: los pendientes (`--all`: en todos los estados); ver [worktrees.md](worktrees.md#aprendizajes) |
| `panal learnings accept [--text T] <id>`, `reject <id>`, `rm <id>` | guarda uno (con otras palabras), lo rechaza, o quita uno guardado; el tema *Aprendizajes de las revisiones* del proyecto se actualiza |
| `panal browser [open\|url\|close\|status\|mcp] [--session ID]` | el Chrome propio de la sesión (dentro de una sesión: el suyo). `open` (por defecto) lo abre e imprime su dirección de DevTools; `url` solo la imprime; `close` lo cierra; `status` muestra los ajustes y el Chrome y `npx` encontrados; `mcp` corre el servidor MCP de navegador conectado a él (lo que reciben Claude Code y codex). Ver [configuration.md](configuration.md#navegador-para-los-agentes) |
| `panal mcp [--sock S]` | el servidor MCP de panal por stdio, ligado a la sesión donde corre: `peers`, `msg_send`, `msg_read`, `wait`, `session_status`, `history_search`, `history_get` (lo que reciben las sesiones de agente). Ver [mcp.md](mcp.md) |

## Git

| comando | |
|---|---|
| `panal diff [--stat] <sessionId\|worktreeId>` | diff unificado de la sesión (worktree: contra su base; misma carpeta: contra `HEAD`). Con `--stat`, resumen por archivo, commits por delante y totales |
| `panal worktrees <proyecto>` | worktrees de panal del proyecto: `ID BRANCH BASE STATE GIT SESSIONS PATH`, con `STATE` = `live`, `exited` u `orphan` |
| `panal worktree rm [--force] [--delete-branch] [--dry-run] [--trust-teardown\|--no-teardown] <id>` (o `remove`) | elimina un worktree, corriendo antes en él el `worktree.teardown` del repositorio si confiaste en él ([worktrees.md](worktrees.md#preparar-los-worktrees-nuevos)). `--dry-run` solo dice qué se perdería y el teardown |
| `panal worktree rm --merged [--dry-run] [--trust-teardown\|--no-teardown] <projectId\|nombre>` | elimina los worktrees huérfanos del proyecto ya mergeados y limpios, con sus ramas (antes el teardown en cada uno); nunca fuerza. `--dry-run` los lista |
| `panal worktree merge <id>` | `git merge --no-ff` de su rama en la carpeta principal |
| `panal worktree pr [--no-open] <id>` | sube su rama (`git push -u`, nunca forzado) e imprime la página para crear el pull request hacia la base (GitHub / GitLab), y la abre salvo con `--no-open`. Otros servidores: solo el push |
| `panal worktree open [--finder] <id>` | abre el worktree en el editor (`git.editor`) o, con `--finder`, en Finder |

Las reglas de seguridad de `rm`, `merge` y `pr` están en [worktrees.md](worktrees.md#acciones).

## `panal notify`

Lo usan los hooks de los agentes, pero también puedes llamarlo tú (o un script) **dentro de una
sesión**. Nunca arranca el daemon y tiene timeout de 3 s.

```sh
panal notify --kind permission --message "¿Borro node_modules?"
panal notify --activity "Ejecutando migraciones"
panal notify --state idle
```

| flag | |
|---|---|
| `--session ID` | sesión (por defecto `$PANAL_SESSION`, que el daemon inyecta en cada sesión) |
| `--state S` | `running`, `waiting_input` o `idle` (alias: `waiting`, `done`) |
| `--kind K` | `permission`, `question`, `done` o `error`; si no das `--state`, lo implica (`permission`/`question` → `waiting_input`, `done`/`error` → `idle`) |
| `--message M` | texto de la notificación |
| `--activity A` | línea de actividad; sin `--state` solo actualiza eso |
| `--sock RUTA` | socket del daemon (por defecto el de la regla de abajo) |
| `--from-hook claude\|codex` | lee el payload de un hook: Claude Code por stdin, codex como último argumento |
| `--statusline` | la línea de estado de Claude Code: informa el uso que recibe por stdin y corre tu propio comando de línea de estado con él (ver [configuration.md](configuration.md#uso-y-límites-del-plan)) |

Con `--from-hook` no imprime nada y **siempre** sale con 0 (timeout de 2 s, payload de hasta
1 MiB): nunca bloquea ni rompe al agente. Fuera de una sesión de panal (sin `--session` ni
`$PANAL_SESSION`) no hace nada. `--statusline` imprime solo lo que imprime tu línea de estado y
siempre sale con 0.

## Variables de entorno

| variable | |
|---|---|
| `PANAL_HOME` | un solo directorio que sustituye a `~/.panal` y `~/.config/panal` (útil para pruebas) |
| `PANAL_NOTIFY` | `off` desactiva todas las notificaciones de escritorio de la app y del daemon (nativas y alternativa), diga lo que diga `settings.yaml`. Defínela, junto con `PANAL_HOME`, en cualquier instancia de prueba o demo |
| `PANAL_SESSION` | id de la sesión; el daemon lo inyecta en cada sesión y `notify` lo usa por defecto |
| `PANAL_SOCK` | socket del daemon; inyectado en cada sesión. Se ignora si `PANAL_HOME` está definido |

### Qué daemon usa un comando

1. Si `PANAL_HOME` está definido, **manda siempre**: se usa `$PANAL_HOME/d.sock`.
2. Si no, `$PANAL_SOCK` (dentro de una sesión). En ese caso la CLI nunca arranca otro daemon.
3. Si no hay ninguno, `~/.panal/d.sock`.

Así `PANAL_HOME=/tmp/x panal stop` lanzado desde dentro de una sesión va a `/tmp/x` y no al
daemon que aloja la sesión. Ver [architecture.md](architecture.md#entorno-de-las-sesiones).
