# Configuración

[English](../configuration.md) · **Español**

## Rutas

| | por defecto | con `PANAL_HOME=/x` |
|---|---|---|
| socket, pid y log del daemon | `~/.panal/{d.sock,d.pid,daemon.log}` | `/x/…` |
| perfiles, proyectos y ajustes | `~/.config/panal/{profiles.yaml,projects.json,settings.yaml}` | `/x/…` |
| instrucciones para los agentes (un archivo por tema) | `~/.config/panal/instructions/<tema>.md` | `/x/instructions/…` |
| perfil del navegador propio de cada sesión | `~/.panal/browsers/<sessionId>/` | `/x/browsers/…` |
| archivos de hooks generados | `~/.panal/hooks/` | `/x/hooks/` |
| worktrees de las sesiones | `~/.panal/worktrees/<proyecto>-<projectId>/<sessionId>/` (o `git.worktree_dir`) | `/x/worktrees/…` |
| registro de worktrees | `~/.panal/worktrees.json` | `/x/worktrees.json` |
| sesiones a restaurar y su scrollback | `~/.panal/sessions.json`, `~/.panal/scrollback/<id>.log` | `/x/…` |
| mensajes entre sesiones | `~/.panal/messages.json` | `/x/messages.json` |
| revisiones de pull requests y los aprendizajes que propusieron los revisores | `~/.panal/{reviews.json,learnings.json}` | `/x/…` |
| el uso del plan más reciente de cada agente | `~/.panal/usage-plans.json` | `/x/usage-plans.json` |
| sesiones pasadas | `~/.panal/history/<id>.{json,txt}` | `/x/history/…` |

- Los directorios se crean con permisos `0700` y el socket con `0600`.
- En macOS la ruta de un socket unix tiene un límite de unos 104 bytes: si usas `PANAL_HOME`,
  que sea una ruta corta (`/tmp/agt`, no una carpeta temporal larga de `/var/folders/…`).
- `profiles.yaml` y `settings.yaml` son opcionales. Cuando la app (o una RPC) los guarda, la
  escritura es atómica y deja la versión anterior en `<archivo>.bak`.

## Agentes: catálogo y detección

panal trae un catálogo de CLIs de agentes conocidos. Un agente cuenta como **instalado** si su
binario se encuentra en el `PATH` del daemon o en el de tu shell de login (`$SHELL -l -i -c`); esa
búsqueda se guarda en caché 5 minutos. `panal profiles scan` o **Re-escanear** en *Ajustes →
Agentes* la refrescan.

**Instalar desde la app**: un agente del catálogo que no está instalado tiene un botón **Instalar**
en *Ajustes → Agentes*. Primero muestra el comando exacto (varios son `curl … | bash`) y después lo
corre en una sesión de terminal nueva del proyecto actual, en tu shell de login, así ves su salida y
puedes escribir una contraseña si la pide; el shell queda abierto después. Una instalación que sale
bien vuelve a detectar los agentes. Solo se corren los comandos del propio catálogo (el primero de
cada sugerencia; las alternativas se muestran como texto), nunca un valor de `profiles.yaml`.

| id | agente | comando | estado | hooks | notas |
|---|---|---|---|---|---|
| `claude` | Claude Code | `claude` | `hooks` | `claude` | |
| `codex` | Codex CLI | `codex` | `heuristic` | `codex` | `notify` solo avisa el fin de turno, así que "trabajando" lo decide la heurística |
| `opencode` | opencode | `opencode` | `hooks` | `opencode` | un plugin avisa cada turno (inicio, fin, fallo), aprobaciones y preguntas; requiere opencode 2 |
| `gemini` | Gemini CLI | `gemini` | `heuristic` | `gemini` | no hay hook para un turno que falla o se cancela, así que la heurística los devuelve a idle |
| `cursor-agent` | Cursor CLI | `cursor-agent` | `heuristic` | `cursor` | la CLI no corre hooks de fin de turno desde plugins; patrones de atención `Run this command\?` y `Skip & tell the agent what to do instead` (sus menús de aprobación) |
| `copilot` | GitHub Copilot CLI | `copilot` | `heuristic` | | |
| `aider` | Aider | `aider` | `heuristic` | | patrón de atención `\(Y\)es/\(N\)o` |
| `amp` | Amp | `amp` | `heuristic` | | |
| `goose` | goose | `goose session` | `heuristic` | | |
| `qwen` | Qwen Code | `qwen` | `heuristic` | | |
| `crush` | Crush | `crush` | `heuristic` | | |
| `kiro` | Kiro CLI | `kiro-cli chat` | `heuristic` | | nombre del binario sin verificar |
| `hermes` | Hermes Agent | `hermes --cli` | `hooks` | `hermes` | una vez conectado ([Hermes Agent](#hermes-agent)), sus hooks informan cada turno, aprobaciones, preguntas y el contexto; hasta entonces, la heurística y el patrón de atención `\[o\]nce\s+\|\s+\[s\]ession`. Reanuda por id de sesión (`--resume <id>`) o, sin él, con `-c` (la última sesión de esa carpeta). Solo se lanza si `hermes` está instalado y el perfil sigue activado; `args` y `resume_args` se pueden cambiar |
| `shell` | Shell | `$SHELL` (o `/bin/sh`) | `heuristic` | | siempre disponible |

- **estado** (`status`): `hooks` = el estado lo deciden eventos explícitos (hooks / `notify`) y la
  heurística solo se usa hasta el primer evento; `heuristic` = salida → trabajando, unos segundos sin
  salida → inactivo. Ver [attention-and-activity.md](attention-and-activity.md).
- **hooks** (`setup_hooks`): integración que panal configura al lanzar el agente.
- Los agentes no instalados (o desactivados) no salen en el menú **+** ni en ⌘N; en *Ajustes* sí,
  con el comando de instalación y un enlace.

## `profiles.yaml`

Una clave `version` (el [formato del archivo](compatibility.md#formatos-de-archivo)) y una lista
`profiles:` (los archivos de antes de la 0.4.0 son solo la lista, y se siguen leyendo). Cada entrada
tiene un `id` obligatorio y único, y se **superpone** al catálogo:

| campo | |
|---|---|
| `id` | identificador (letras, dígitos, `.`, `_`, `-`) |
| `name` | nombre visible |
| `extends` | id del perfil del que hereda (solo perfiles propios) |
| `enabled` | `false` lo oculta de los menús; por defecto `true` (no se hereda) |
| `order` | posición explícita (menor primero); sin ella cuenta la posición en la lista |
| `cmd` | comando; se expanden `$VARIABLES` |
| `args` | lista de argumentos |
| `env` | mapa `CLAVE: valor` (los valores también expanden `$VARIABLES`) |
| `status` | `hooks` o `heuristic` |
| `setup_hooks` | `claude`, `codex`, `gemini`, `opencode`, `cursor`, `hermes` o `none` |
| `idle_seconds` | segundos sin salida para pasar a inactivo (sobrescribe el valor del daemon, 3 s) |
| `attention_patterns` | expresiones regulares (sintaxis de Go) sobre la salida reciente sin ANSI; una coincidencia marca la sesión como esperando tu respuesta |
| `resume_args` | argumentos que se añaden (después de `args`) al reanudar una sesión de este perfil tras un reinicio del daemon cuando no hay id de sesión del agente que reanudar; p. ej. `["--continue"]`. El catálogo lo define para opencode y Cursor CLI (`--continue`) y Hermes (`-c`): la última sesión del proyecto. claude, codex, gemini, opencode, Cursor CLI y Hermes reanudan por id (con su integración) y solo lo usan como alternativa. No aparece en el editor de la app (guardar desde la app lo conserva) |
| `model_flag` | la flag que pasa el modelo elegido, p. ej. `--model` o `-m` (`none`: el agente no acepta modelo). El catálogo la define para Claude Code, Gemini CLI, Cursor CLI, Copilot CLI, Aider y Qwen Code (`--model`) y para codex y Hermes (`-m`); opencode recibe el modelo en su configuración en línea. Sin ella no se puede elegir modelo. No aparece en el editor de la app (guardar desde la app la conserva) |
| `models_cmd` | argumentos de `cmd` que imprimen los modelos del agente, uno por línea como `id` o `id - Nombre` (se saltan los encabezados y las líneas con espacios); p. ej. `[models]`. El catálogo usa `opencode models` y `cursor-agent models`, la caché de modelos de codex (`$CODEX_HOME/models_cache.json`) y los alias de Claude Code (`fable`, `opus`, `sonnet`, `haiku`). Sin lista, el modelo se escribe. No aparece en el editor de la app |

### Modelos

El selector de modelo (**+** → agente → *Modelo* en una sesión nueva, y el revisor de pull
requests) le pide sus modelos al propio agente al abrirse, ejecutándolo directamente (sin shell)
con un límite de 10 segundos, y guarda la respuesta 10 minutos (↻, o `panal models --refresh
<perfil>`, vuelve a preguntar). Los modelos nuevos aparecen sin actualizar panal. La primera opción
es siempre el predeterminado del agente: ninguna flag. Un modelo es un solo argumento: no puede
empezar con `-`, tener espacios ni caracteres de control, ni pasar de 200 caracteres. El modelo
elegido va en la línea de comandos después de `args` (`--model sonnet`) y se vuelve a pedir al
reanudar la sesión.

### Reglas de combinación

- **Entrada con el id de un agente del catálogo**: solo cambia los campos que pongas; el resto
  (incluido `setup_hooks`) se hereda. Un campo vacío u omitido hereda; `setup_hooks: none` desactiva
  la integración; `args: []` vacía los argumentos heredados. Una entrada del catálogo no puede usar
  `extends`.
- **Id nuevo sin `extends`**: perfil propio; `cmd` es obligatorio.
- **Id nuevo con `extends: <id>`**: variante. Hereda todo del padre ya resuelto (con tus cambios
  incluidos) y sus campos se aplican encima; `args`, `env` y `attention_patterns` **reemplazan** a
  los del padre (no se mezclan). El nombre por defecto de una variante es su id.
- **Orden**: primero las entradas del archivo, por `order` o por posición; después los agentes del
  catálogo que el archivo no menciona, en el orden del catálogo. El primero activado e instalado es
  el de ⌘N. Una entrada que solo tiene `- id: x` sirve para fijar la posición de un agente del
  catálogo.
- **Errores**: un error en una entrada (regex inválida, `extends` desconocido o cíclico, falta
  `cmd`, `setup_hooks` desconocido…) solo inutiliza esa entrada; se ve en `panal profiles` y en
  *Ajustes*. Los errores de estructura (YAML inválido, id vacío o duplicado) invalidan el archivo entero: los
  comandos que lo leen fallan hasta que lo corrijas.

```yaml
version: 1
profiles:
  - id: claude-yolo           # variante
    name: Claude (sin permisos)
    extends: claude
    args: ["--dangerously-skip-permissions"]
  - id: claude
    env: {CLAUDE_CODE_USE_BEDROCK: "1"}
  - id: gemini
    enabled: false
  - id: mio                   # perfil propio
    cmd: $HOME/bin/mi-agente
    args: []
    env: {}
    status: heuristic         # hooks | heuristic
    setup_hooks: none         # claude | codex | gemini | opencode | cursor | hermes | none
    idle_seconds: 3
    attention_patterns:
      - '\(y/n\)'
```

### Edición desde la app

*Ajustes → Agentes* (⌘,, el ⚙ de la sidebar o *panal → Preferencias…*) permite activar y
desactivar, reordenar (arrastrar o ▲▼), *Editar* (nombre, comando, argumentos, entorno
`CLAVE=valor`, modo de estado, integración de hooks, segundos de inactividad y patrones de
atención), *Duplicar como variante*, *+ Agente personalizado*, *Borrar* (perfiles propios) o
*Restablecer* (agentes del catálogo modificados) y *Re-escanear*.

Al guardar desde la app (RPC `profile.save`, `profile.delete`, `profile.reorder`) el archivo se
reescribe en **formato canónico**: una entrada por perfil en el orden del menú, solo con los campos
que difieren de lo heredado (los agentes del catálogo sin cambios quedan como `- id: x`) y sin
`order`. **Los comentarios no se conservan.** El archivo se relee en cada `spawn` y cada listado,
así que también puedes editarlo a mano.

## `settings.yaml`

Todas las claves son opcionales; las que faltan toman el valor por defecto.

| clave | por defecto | |
|---|---|---|
| `ui.language` | `auto` | idioma de la app: `auto`, `en` o `es` (ver [Idioma](#idioma)) |
| `ui.appearance` | `system` | colores de la app (barra lateral, barras de título, Ajustes): `system` sigue el modo claro/oscuro de macOS, o `dark` / `light`. Las terminales usan su propio `terminal.theme` |
| `ui.suggest_commands` | `true` | los comandos de shell de la última respuesta de un agente, sobre su terminal, para pegarlos en una sesión shell (ver [attention-and-activity.md](attention-and-activity.md#comandos-para-correr)) |
| `terminal.font_family` | `"SF Mono", Menlo, Monaco, monospace` | una lista CSS de fuentes; se usa la primera instalada. Vacío: el valor por defecto |
| `terminal.font_size` | `13` | puntos, entre 8 y 32. ⌘= / ⌘- / ⌘⌥0 lo cambian (y lo guardan) desde cualquier parte de la app |
| `terminal.line_height` | `1.15` | múltiplo del tamaño de fuente, entre 1.0 y 2.0 |
| `terminal.cursor_style` | `block` | `block`, `bar` o `underline` |
| `terminal.theme` | `bright-lights` | paleta integrada, cada una con nombre de un disco. Oscuras: `bright-lights` (*Turn On the Bright Lights*), `room-on-fire` (*Room on Fire*), `is-this-it` (*Is This It*), `funeral` (*Funeral*), `silent-alarm` (*Silent Alarm*), `z` (*Z*). Claras: `it-still-moves` (*It Still Moves*), `alphabetical` (*Alphabetical*), `hot-fuss` (*Hot Fuss*). Los nombres retirados siguen funcionando y eligen la paleta más parecida: `panal-dark` → `bright-lights`, `panal-light` → `alphabetical`, `solarized-dark` → `z`, `solarized-light` → `hot-fuss`, `dracula` → `funeral`, `gruvbox-dark` → `is-this-it`, `nord` → `silent-alarm`. Un nombre desconocido vuelve a `bright-lights` |
| `notify.enabled` | `true` | notificaciones (de la app y del daemon) |
| `notify.sound` | `true` | sonido, solo en aprobaciones y preguntas |
| `notify.notify_on_approval` | `true` | avisar cuando un agente pide una aprobación |
| `notify.notify_on_question` | `true` | avisar cuando un agente te pregunta algo |
| `notify.notify_on_done` | `true` | avisar cuando un agente termina su turno |
| `notify.notify_on_error` | `true` | avisar cuando un turno falla |
| `notify.notify_on_stall` | `true` | aviso discreto cuando un turno parece trabado |
| `notify.fallback` | `none` | cuando no se pueden usar las notificaciones nativas (sin bundle `.app`, sin permiso): `none` no las muestra (`daemon.log` dice por qué, una vez) y `osascript` las envía con AppleScript, que macOS muestra como *Editor de Scripts* (al pulsarlas se abre Editor de Scripts, no panal). `PANAL_NOTIFY=off` en el entorno las desactiva todas igualmente. Ver [attention-and-activity.md](attention-and-activity.md#con-la-app-cerrada) |
| `activity.stall_seconds` | `180` | segundos sin salida ni eventos para marcar «¿trabado?»; `0` lo desactiva |
| `git.editor` | `""` | para «Abrir en editor»: un comando en el `PATH` (`code`, `cursor -n`, `zed`), una ruta absoluta o el nombre de una app de macOS (`Visual Studio Code`, `Cursor.app`). Vacío: `code` si está en el `PATH`, si no Finder |
| `git.worktree_dir` | `""` | dónde crear los worktrees (ruta absoluta o `~/…`). Vacío: `~/.panal/worktrees` (o `$PANAL_HOME/worktrees`) |
| `git.default_mode` | `worktree` | `worktree` o `same`: dónde el menú **+** (y ⌘N) empieza un agente nuevo en un proyecto donde aún no elegiste. Las shells siempre empiezan en la carpeta del proyecto. Antes de 0.7.0 el default era `same`; un archivo que diga `same` lo conserva |
| `sessions.restore` | `ask` | qué hace un daemon al arrancar con las sesiones que estaban vivas cuando se detuvo el anterior: `ask` (dejarlas `suspended` hasta que las reanudes o descartes), `always` (reanudarlas enseguida) o `never` (descartarlas). Ver [architecture.md](architecture.md#persistencia-y-reanudación) |
| `messages.enabled` | `true` | mensajes entre las sesiones de un proyecto (`panal msg`): si se apaga, los envíos se rechazan y los hooks de los agentes no entregan nada. Ver [messages.md](messages.md) |
| `messages.auto_deliver` | `true` | el modo de mensajes de los proyectos que no eligieron uno (cada proyecto lo cambia con el botón ⇄ / ⏸ de la barra lateral o con `panal project set --messages`): `true` es automático (el mensaje le llega a su sesión en cuanto puede recibirlo y la despierta si está inactiva, nunca sobre texto escrito sin enviar, como mucho 5 veces por sesión hasta que vuelvas a intervenir en ella y 20 por proyecto cada 10 minutos), `false` es manual (los mensajes esperan a que los entregues tú). Ver [messages.md](messages.md#automático-o-manual-por-proyecto) |
| `browser.enabled` | `true` | cada sesión tiene su propio Chrome aislado; ver [Navegador para los agentes](#navegador-para-los-agentes) |
| `mcp.enabled` | `true` | las sesiones de agente reciben el servidor MCP de panal (sesiones, mensajes, esperar, estado, historial); ver [mcp.md](mcp.md) |
| `browser.headless` | `true` | corre esos navegadores sin ventana (los miras en la pestaña **Navegador** de la sesión) |
| `browser.path` | `""` | un ejecutable compatible con Chrome; vacío: Google Chrome, Chromium, Microsoft Edge o Brave, el que esté instalado |
| `history.enabled` | `true` | guardar las sesiones de agente que terminan, para buscarlas; ver [Sesiones pasadas](#sesiones-pasadas) |
| `history.keep` | `300` | cuántas sesiones terminadas se guardan (1–5000); las más viejas se van primero |
| `usage.enabled` | `true` | las sesiones de Claude Code informan su contexto, costo y límites del plan con una línea de estado que agrega panal (la tuya sigue corriendo), y las de codex los límites de su plan; ver [Uso y límites del plan](#uso-y-límites-del-plan) |
| `usage.context_guard` | `off` | qué hace panal cuando el contexto de una sesión pasa `usage.context_threshold`: `off`, `warn` (una notificación) o `compact` (`/compact` en una sesión de Claude Code cuando termina su turno); ver [Cuidar el contexto](#cuidar-el-contexto) |
| `usage.context_threshold` | `75` | qué tan lleno puede estar el contexto de una sesión (porcentaje, de 30 a 95) antes de que actúe el cuidado del contexto |
| `review.auto` | `false` | otro agente revisa solo cada pull request abierto de las sesiones de agente, y otra vez después de cada push; ver [worktrees.md](worktrees.md#revisiones-automáticas) |
| `review.agent` | `""` | el perfil del revisor; vacío: el agente de la sesión |
| `review.model` | `""` | el modelo del agente revisor ([modelos](#modelos)); vacío: el predeterminado del agente. Va con `review.agent`: un proyecto con agente propio usa el predeterminado de ese agente salvo que también defina un modelo |
| `review.rounds` | `3` | revisiones automáticas por pull request (1–10) |
| `review.merge` | `false` | mergear un pull request que el revisor aprobó cuando sus checks pasan |
| `review.learnings` | `approve` | las lecciones que proponen los revisores: `approve` (tú decides), `auto` (se guardan al instante) u `off` |
| `review.fix` | `off` | los cambios pedidos en un pull request en el que no trabaja ninguna sesión: `off`, `ask` (un botón Corregir) o `auto` (una sesión nueva los hace; ver [worktrees.md](worktrees.md#corregir-pull-requests-en-los-que-no-trabaja-ninguna-sesión)) |
| `review.fix_agent` | `""` | el perfil que los hace; vacío: el agente que trabajó en el pull request |
| `review.block` | `false` | el veredicto es un commit status (`panal/review`) y panal mergea solo lo que el revisor aprobó en el último commit (ver [worktrees.md](worktrees.md#bloquear-merges-sin-la-aprobación-del-revisor)) |

```yaml
version: 1
ui:
  language: auto
  appearance: system
  suggest_commands: true
notify:
  enabled: true
  sound: true
  notify_on_approval: true
  notify_on_question: true
  notify_on_done: true
  notify_on_error: true
  notify_on_stall: true
  fallback: none
activity:
  stall_seconds: 180
git:
  editor: ""
  worktree_dir: ""
  default_mode: worktree
sessions:
  restore: ask
messages:
  enabled: true
  auto_deliver: true
terminal:
  font_family: '"SF Mono", Menlo, Monaco, monospace'
  font_size: 13
  line_height: 1.15
  cursor_style: block
  theme: bright-lights
```

Cuándo se lee:

- `notify.*` se relee en cada notificación (en la app y en el daemon).
- `activity.stall_seconds` se lee al lanzar cada sesión: afecta a las sesiones nuevas.
- `git.worktree_dir` se lee al crear cada worktree (y al listar los de un proyecto).
- `git.editor` se lee en cada «Abrir en editor».
- `sessions.restore` se lee al arrancar el daemon.
- `messages.enabled` se lee en cada mensaje enviado y en cada hook que podría entregar uno;
  `messages.auto_deliver`, cada vez que llega un mensaje o una sesión queda inactiva.
- `ui.appearance` y `terminal.*` los lee la app al cargar (y al abrir Ajustes); los cambios hechos
  en la app se aplican al momento a todas las terminales abiertas. Una edición a mano se aplica al
  recargar la ventana.

*Ajustes → Notificaciones* edita las claves `notify.*` y `activity.stall_seconds` (RPC
`settings.save`). Al guardar, el archivo se edita directamente: **se conservan** las claves
desconocidas y los comentarios, y los campos que un cliente no envía mantienen su valor. Si el
archivo no se puede interpretar se usan los valores por defecto (y se anota en el log); al guardar
se reemplaza.

*Ajustes → Git* edita `git.editor`, `git.worktree_dir` y `git.default_mode`. *Ajustes → General*
edita `ui.language`, `sessions.restore`, `messages.enabled`, `messages.auto_deliver`, `browser.enabled`, `browser.headless`, `mcp.enabled`, `usage.enabled`, `usage.context_guard`, `usage.context_threshold` y `history.enabled` (se guardan al momento). *Ajustes → Apariencia* edita
`ui.appearance` y `terminal.*`, con vista previa; los cambios se aplican al momento a las terminales
abiertas y se guardan enseguida.

### Idioma

`ui.language` elige el idioma de la app:

- `auto` (por defecto): el primero entre inglés y español que aparezca en los idiomas preferidos de
  macOS, luego en `LC_ALL` / `LC_MESSAGES` / `LANG` (se ignoran `C`/`POSIX`); si no, inglés;
- `en`: inglés;
- `es`: español.

Se elige en *Ajustes → General* y localiza la interfaz de la app, su menú y las notificaciones. La
salida de la CLI y los mensajes de error del daemon y de las RPC están siempre en inglés; los
rechazos que ve el usuario llevan un código de error estable, para que la app pueda mostrarlos en su
idioma. Cualquier otro valor se trata como `auto`.


### Hermes Agent

Hermes solo lee hooks de su propio `config.yaml` (`$HERMES_HOME/config.yaml`, por defecto
`~/.hermes/config.yaml`), así que, a diferencia de los otros agentes, su integración no se arma en
cada lanzamiento: lo conectas una vez, en **Ajustes → Agentes → Hermes Agent → Conectar con panal** o
con `panal hermes connect`. Eso agrega una entrada a seis eventos de hooks de Hermes
(`pre_llm_call`, `pre_tool_call`, `post_api_request`, `on_human_input_request`,
`on_human_input_resolved`, `on_session_end`), cada una con `<panal> notify --from-hook hermes`, y
las variables de panal a `terminal.client_env_passthrough`:

```yaml
terminal:
  client_env_passthrough: [PANAL_SESSION, PANAL_SESSION_PROOF, PANAL_SOCK, PANAL_HOME]
hooks:
  pre_tool_call:
    - command: "/Applications/panal.app/Contents/MacOS/panal notify --from-hook hermes"
      timeout: 5
```

- Solo cambian esas líneas: tus propios hooks y el resto del archivo (comentarios, líneas en
  blanco) quedan como estaban. El primer cambio a un archivo existente deja una copia al lado,
  `config.yaml.panal-backup`.
- Hermes corre todas sus sesiones en un solo proceso de fondo (su gateway), que arranca la primera.
  Sus hooks corren ahí, así que su entorno no dice a qué sesión de panal pertenecen: panal la busca
  por el id de sesión de Hermes del payload, a través de la carpeta que Hermes guardó para ella en
  su `state.db` (leída con el comando `sqlite3`, solo lectura), y recuerda el id. Sin `sqlite3` solo
  informan las sesiones reanudadas (cuyo id panal ya conoce). Una sesión de Hermes fuera de panal no
  coincide con ninguna y sus hooks no cambian nada.
- Las herramientas que corre Hermes (su terminal) también corren en el gateway.
  `client_env_passthrough` les pasa `PANAL_SESSION` y `PANAL_SESSION_PROOF` de la sesión, un secreto
  por sesión que le prueba al daemon que un `panal msg send` desde una herramienta de Hermes viene de
  esa sesión (ver [Mensajes › Seguridad](messages.md#seguridad)).
- Hermes te pide aprobar cada hook la primera vez que lo ve (en `hermes --cli`) y lo recuerda en
  `shell-hooks-allowlist.json`. panal nunca los aprueba por ti.
- Si panal cambia de lugar (otra ruta para la app), los hooks apuntan a la anterior: la fila del
  agente en Ajustes dice que están desactualizados (**Actualizar**), y `panal hermes status` también.
- **Desconectar** (o `panal hermes disconnect`) quita las entradas de panal, las listas de eventos
  que quedan vacías y los nombres de panal en `client_env_passthrough`.
- Si lo conectaste con panal 1.4, Ajustes muestra los hooks como desactualizados: **Actualizar**
  agrega los nombres de `client_env_passthrough`.
- Solo el archivo del perfil por defecto: un perfil de Hermes (`hermes -p <nombre>`) lee su propio
  `config.yaml`, que panal no toca.

Conectada, una sesión de Hermes muestra cuándo trabaja, qué herramienta corre, cuándo espera una
aprobación, una pregunta `clarify` o una contraseña de sudo, cuándo termina el turno (listo,
interrumpido o con error), su modelo y su contexto. Su id de sesión permite reanudarla tras un
reinicio con `--resume <id>`. Hermes no recibe las instrucciones para los agentes ni el servidor MCP
de panal.

### Grok Bot

Grok Bot corre comandos en tu Mac con sus herramientas locales, así que puede manejar la CLI de
panal: ver tus proyectos, agentes y sesiones, y pasarle trabajo de código a tus propios agentes
(Claude Code, codex, opencode…), que usan tus propios planes.

**Configurarlo, una vez:** en **Ajustes → Agentes → Grok Bot**, *Copiar la instrucción* y mandársela
a Grok Bot. Corre `panal grokbot skill` y guarda la salida como una skill personal en su store (se
sincroniza a cada máquina donde corre). *Ver la skill* muestra lo que aprende. No se escribe nada
en los archivos de Grok Bot.

**Qué puede hacer:** panal sabe que un pedido viene de Grok Bot cuando el comando `panal` corre bajo
su app (`Grok Bot`, `Grok Bot Helper`). Desde ahí puede:

- leer: `panal project list|profiles|ls --json`, `tail`, `diff`, `wait`, `history`;
- pedir un agente con una tarea: `panal spawn --worktree --prompt "…" <proyecto> <agente>`. **No
  arranca nada hasta que lo apruebes**: la app muestra quién pide, el agente, el proyecto, dónde
  (carpeta o worktree nuevo) y la tarea, con una notificación si la ventana no está al frente. Sin
  respuesta, el pedido vence en 10 minutos. `panal launch` los lista y responde desde una terminal.
  Grok Bot no puede confiar en el setup de worktrees de un repositorio ni abrir shells. En los
  proyectos que marques en **Ajustes → Agentes → Grok Bot → Aprobar solo en** (o `panal project set
  <proyecto> --auto-approve-bots on`), un pedido en un **worktree nuevo** arranca sin preguntarte,
  hasta 3 sesiones de Grok Bot corriendo en ese proyecto; pasado eso, o en la carpeta del proyecto,
  pregunta como siempre. panal te avisa cada vez con una notificación. Grok Bot no puede cambiar
  este ajuste;
- nada más: cerrar sesiones, mensajes, merges, pushes, pull requests, worktrees y ajustes se rechazan
  (`bot_forbidden`).

Las sesiones que abrió llevan la etiqueta **Grok Bot** en la barra lateral. Este control mantiene a
Grok Bot dentro de lo que permites; no es una barrera de seguridad contra software que ya corre como
tú.

## Instrucciones para los agentes

*Ajustes → Instrucciones* guarda instrucciones que panal les da a los agentes que lanza al empezar
cada sesión, organizadas por temas: seguridad, arquitectura, manejo de datos, git o cualquier otro.
Sirven para tus propias reglas ("nunca hagas force-push", "usa pnpm", "para pruebas en navegador usa
el de panal, no mi Chrome"); las instrucciones que comparte tu equipo van en el `AGENTS.md` /
`CLAUDE.md` del repositorio.

Cada tema es un archivo Markdown en `~/.config/panal/instructions/<tema>.md`, privado (`0600`) y
fuera del repositorio, con un encabezado (front matter) que también puedes editar a mano:

```markdown
---
title: Git
description: Ramas, commits, pull requests y merges
load: on_demand      # o always
projects: all        # o [<projectId>, …]
enabled: true
order: 40
---

- Trabaja en una rama, nunca en main.
- Nunca hagas force-push.
```

Un archivo sin encabezado se carga siempre, en todos los proyectos.

- **Carga.** Un tema `always` ("siempre") entra completo en la sesión al empezar. Un tema
  `on_demand` ("cuando haga falta") solo muestra ahí su nombre y su descripción; el agente corre
  `panal instructions show <tema>` para leerlo cuando el trabajo lo toca (como una skill), así los
  temas largos no ocupan contexto en cada sesión.
- **Proyectos.** Un tema aplica a todos los proyectos o solo a los que lista (en la app: *solo
  algunos*); los proyectos que ya no existen se ignoran.
- **Límites.** 16 KiB por tema; como máximo 32 KiB de texto `always` por sesión (pasado eso, los
  temas que faltan se listan para leerlos cuando haga falta). La pestaña muestra el tamaño de lo que
  recibe una sesión y avisa pasados 8 KiB.
- **Vista previa.** La pestaña muestra el texto exacto que recibe una sesión de un proyecto;
  `panal instructions [<proyecto>]` también lo imprime y `panal instructions list` lista los
  temas.
- **Claude Code** (`setup_hooks: claude`) las recibe en su hook `SessionStart`, así que también
  después de `/clear`, al reanudar o al compactar, incluso con `messages.enabled: false`.
- **codex** (`setup_hooks: codex`) las recibe como `-c developer_instructions=…` en esa invocación.
  Si tu `~/.codex/config.toml` (o `$CODEX_HOME/config.toml`) ya define `developer_instructions`,
  panal no lo toca y las sesiones de codex no reciben estas (la pestaña lo avisa).
- **Gemini CLI** (`setup_hooks: gemini`) las recibe en su hook `SessionStart` (inicio, reanudación,
  `/clear`), en carpetas en las que Gemini confía.
- **opencode** (`setup_hooks: opencode`) las recibe como archivo de instrucciones
  (`hooks/instructions/<proyecto>.md`) listado en su configuración de esa sesión.
- **Cursor CLI** (`setup_hooks: cursor`) las recibe en su hook `sessionStart`, cuando empieza un chat
  (un chat reanudado ya las tiene).
- Los demás agentes no tienen forma de recibirlas sin editar sus archivos, cosa que panal nunca
  hace; la pestaña los lista.

Los cambios aplican a las sesiones que empiecen después de guardar.

**Aprendizajes de las revisiones.** Un proyecto cuyo revisor propone aprendizajes tiene un tema que
mantiene panal, `learnings-<projectId>` (*Aprendizajes de las revisiones*): `always`, solo para ese
proyecto, con los aprendizajes que aceptaste. Sus líneas se manejan en **Ajustes → Agentes → Revisor
de pull requests** o con `panal learnings` (ver [Aprendizajes](worktrees.md#aprendizajes)), no
editando el archivo: panal lo reescribe cuando cambian. Si lo desactivas o lo mueves aquí, se respeta.

## Sesiones pasadas

Cuando una sesión de agente termina (sale, la detienes o la descartas estando suspendida), panal la
guarda en `~/.panal/history/` (`<id>.json` y `<id>.txt`, que solo tú puedes leer):

- su nombre, agente, modelo, proyecto, carpeta, ramas y cuándo empezó y terminó;
- los prompts que escribiste, en los agentes con una transcripción legible (hoy, Claude Code);
- el texto de su terminal como texto plano (sin colores ni movimientos del cursor), los últimos
  512 KB.

Antes de escribir nada, lo que parece un secreto (claves de API, tokens, claves privadas,
`password=…`) se reemplaza por `[redacted]`. Los shells no se guardan, ni las sesiones que suspende
un daemon al detenerse (no terminaron). `history.keep` (300) es cuántas se guardan: las más viejas
se van primero. `history.enabled: false` deja de guardar las nuevas (las que ya están se quedan
hasta que las borres, o borres la carpeta).

El reloj de la barra lateral (⌘⇧F; en Linux, Ctrl+Shift+H) abre **Sesiones pasadas**: buscas
mientras escribes (cada palabra debe aparecer en la sesión), en el proyecto actual o en todos, lees
una sesión con sus prompts y su texto, la **Retomas** o la **Borras**. **Retomar** abre una sesión
nueva del mismo agente en la misma carpeta que continúa su conversación (`claude --resume <id>`,
`codex resume <id>`); aparece cuando el agente informó el id de su conversación y todavía existen
el proyecto, el perfil y la carpeta. Desde el CLI:
[`panal history`](cli.md#panal-history---project-p--n-n-palabras).

## Navegador para los agentes

Los agentes prueban aplicaciones web, abren páginas y toman capturas. Si no se hace nada, usan tu
propio Chrome: mueven y cambian el tamaño de su ventana, abren pestañas entre las tuyas y ven tus
sesiones iniciadas. panal le da a cada sesión **su propio Chrome**:

- con su propio perfil en `~/.panal/browsers/<sessionId>/` (ninguna de tus pestañas, cookies,
  extensiones ni sesiones iniciadas), un tamaño de página fijo (1280×800) y su propio puerto de
  DevTools en `127.0.0.1`, desde el 9222;
- **solo se abre cuando el agente lo necesita** y se cierra cuando termina la sesión; el perfil se
  borra cuando se quita la sesión (lo que se inicie ahí dura lo que dura la sesión);
- las sesiones de **Claude Code** y **codex** lo reciben como herramientas de navegador: el servidor
  MCP [`chrome-devtools-mcp`](https://github.com/ChromeDevTools/chrome-devtools-mcp) (con `npx`,
  fijado a una versión, sin estadísticas de uso ni consultas a CrUX), agregado solo para esa
  invocación (`--mcp-config` / `-c mcp_servers…`): su configuración no se toca. Abre el Chrome de la
  sesión con la primera herramienta que use;
- todas las sesiones reciben `PANAL_BROWSER_URL` (`http://127.0.0.1:<puerto>`), y
  `panal browser` abre ese Chrome e imprime la dirección, para cualquier agente o herramienta
  (`connectOverCDP` de Playwright, `connect({browserURL})` de Puppeteer);
- las instrucciones que reciben Claude Code y codex (ver
  [Instrucciones](#instrucciones-para-los-agentes)) les dicen que lo usen y nunca tu Chrome;
- un 🌐 en la fila de la sesión indica que su navegador está abierto; clic para copiar la dirección,
  ⌥-clic para cerrarlo;
- mientras está abierto, la pestaña **Navegador** de la sesión lo muestra en vivo: sus pestañas (se ve la
  que el agente abrió o navegó por última vez; clic en otra para mirarla), la dirección de la página y un
  botón para cerrarlo. Solo muestra: el agente maneja el navegador, tus clics no llegan a la página.

Necesita un navegador compatible con Chrome (Google Chrome, Chromium, Microsoft Edge, Brave o
`browser.path`) y, para las herramientas de navegador, Node.js (`npx`); *Ajustes → General* muestra
lo que encontró. Se apaga con `browser.enabled: false`; por omisión corre sin ventana (lo miras
en la pestaña Navegador); `browser.headless: false` le da además su propia ventana.

Un agente que usa una extensión de navegador (como Claude in Chrome) igual llega a tu Chrome a
través de ella: panal no puede impedirlo, solo le da un navegador mejor y le dice que lo use.

## Uso y límites del plan

Claude Code le pasa a su comando de línea de estado el costo de la sesión, cuánto de su contexto
está lleno y, en los planes Pro y Max, cuánto se usó de los bloques **de 5 horas** y **semanal** del
plan y cuándo se reinicia cada uno. panal lo lee, así que lo ves sin correr `/usage`:

- el pie de la barra lateral muestra una línea, `Usado` y después la marca de cada agente con cuánto
  de su plan lleva usado, por ejemplo `✳ 59%  ⌀ 63%`: de sus dos bloques, el más cerca de su límite,
  en ámbar desde el 75 %, en rojo desde el 90 %. Pasando el mouse por un agente se ven los dos
  bloques y cuándo se reinicia cada uno, y por `Usado` lo que llevan las sesiones abiertas
  (`Sesiones: $58.24 (estimado)`). Sale del informe más nuevo de ese agente, que el daemon guarda
  (`usage-plans.json`) aunque ya no quede ninguna sesión suya y entre reinicios; un bloque que ya se
  reinició deja de mostrarse. **⟳** lo vuelve a leer: el de codex desde sus archivos (sin preguntarle
  a ningún modelo ni gastar cuota); el de Claude llega con la línea de estado de sus sesiones, así
  que muestra el último informado;
- la fila de cada sesión muestra `◔ 42% · $12.30`: cuánto del contexto está lleno y su costo hasta
  ahora (estimado por Claude Code a precio de lista, no lo que cobra tu plan);
- `panal usage` imprime lo mismo: los límites de cada cuenta y el contexto y costo de cada sesión
  (`--refresh`: como ⟳).

Cómo funciona: una sesión que arranca panal recibe una línea de estado (`<panal> notify --statusline`,
en el mismo `--settings` que los hooks) que le informa el uso al daemon y después **corre tu propio
comando de línea de estado** con la misma entrada, así que lo que ves en Claude Code no cambia. El
tuyo se toma del proyecto de la sesión (`.claude/settings.local.json`, `.claude/settings.json`) o de
`~/.claude/settings.json` (`$CLAUDE_CONFIG_DIR`); se conservan el `padding` y el `refreshInterval`
de la de `~/.claude/settings.json`. No se envía nada a ningún otro lado ni se llama a ningún modelo. Claude Code
corre la línea de estado después de cada respuesta, así que los números se actualizan mientras la
sesión trabaja. Los últimos se guardan con la sesión (`sessions.json`), así que tras reiniciar el
daemon se vuelven a ver antes del siguiente informe; una sesión que se reanuda sin su conversación
conserva solo los bloques del plan.

**codex** también informa los límites de su plan (en los planes de ChatGPT): cuando termina un
turno, su hook de notify lee el evento `token_count` más reciente del archivo de la conversación
(`$CODEX_HOME/sessions/…/rollout-…-<thread>.jsonl`, `~/.codex` por defecto) y panal los muestra como
`Codex 5h … sem …` (el bloque más corto, de 5 horas, y el más largo, semanal). Un plan con otros
bloques muestra cuánto duran: el plan gratis tiene uno solo de 30 días, `Codex 30d …`. Una sesión de
codex que arranca (o se reanuda) muestra los límites de la cuenta de inmediato, del más reciente de
esos archivos de la última semana, sea de la conversación que sea. codex no entrega costo ni contexto
por esta vía, así que sus sesiones no muestran `ctx`.

**opencode** informa lo que cuestan sus sesiones: el plugin de panal suma el costo de cada paso
(`session.step.ended`, también el de sus subagentes), según el precio que opencode tiene para el
proveedor y el modelo, y la fila de la sesión lo muestra (`$0.42`). opencode no tiene límites de plan
que mostrar, así que no tiene barras, solo su costo (en su fila y en el total de las sesiones), y solo
con un modelo que cobra. Tras reiniciar el daemon, la fila conserva el último costo hasta el primer paso
de la sesión reanudada, que vuelve a empezar la cuenta.

**Hermes Agent** (conectado) informa qué tan lleno está su contexto después de cada llamada al
modelo (`post_api_request`: los tokens de entrada de la llamada sobre el largo de contexto del
modelo), y la sesión lo muestra como `ctx`. Hermes no les pasa el costo a sus hooks.

Lo que no se mide: otros agentes (Gemini CLI, Cursor y los demás no escriben esto en ningún lugar
que panal pueda leer), y el uso fuera de las sesiones de panal solo aparece cuando una sesión vuelve
a informar. Se apaga con `usage.enabled: false` (o en *Ajustes → General*); aplica a
las sesiones que empiecen después.

### Cuidar el contexto

Una conversación larga llena la ventana de contexto del agente, y un agente cerca del límite
trabaja peor; Claude Code la compacta solo cerca del límite, muchas veces a mitad del trabajo.
*Ajustes → General → Cuidar el contexto de cada sesión* (`usage.context_guard`) actúa antes,
cuando el contexto de una sesión pasa `usage.context_threshold` (75% si no se cambia):

- `warn`: una notificación, una vez cada vez que el contexto pasa el umbral (en la ventana: sin
  insignia ni sonido).
- `compact`: panal escribe `/compact` (con qué conservar: la tarea, las decisiones y por qué, el
  estado actual, lo que falta) en una sesión de **Claude Code** cuando termina su turno. Se
  contiene como la entrega automática de mensajes: solo en reposo en su prompt, nunca mientras
  espera una aprobación o una respuesta, nunca sobre texto que escribiste y no enviaste, nunca
  justo después de escribir, y después de los mensajes que esperan a la sesión. Una vez por
  cruce: antes el contexto tiene que volver a bajar del umbral. Los agentes que panal no puede
  compactar (Hermes) reciben la notificación.

Sea quien sea que la compactó (panal, `/compact` o la compactación de Claude), una conversación
de Claude recupera, junto con sus instrucciones fijas, **lo que panal sabe de la sesión**: la
tarea como la pediste primero y tu último prompt, su carpeta y rama (archivos sin commitear,
commits adelante), y su pull request con la revisión de panal (los cambios pedidos o la
aprobación). No hace falta ningún ajuste.

## Llevar tu configuración a otra computadora

Para tener panal igual en dos computadoras, exporta la configuración a un archivo en una e
impórtalo en la otra: **Ajustes → Exportar / importar**, o desde la terminal:

```sh
panal config export -o panal-config.json      # sin -o: a la salida estándar
panal config import panal-config.json         # muestra qué cambia, pregunta combinar o reemplazar, aplica
```

Lleva el archivo como quieras (AirDrop, una carpeta sincronizada, un pendrive). Es JSON
(`version: 1`). Las credenciales de panal no van, pero las entradas de tus agentes van tal cual,
con su `env` y sus `args`: **si pusiste ahí una API key o un token, queda en el archivo en texto
plano**, así que trata el archivo como tratarías esa clave (no lo subas a un repo ni lo compartas).

### Qué va en el archivo

| en el archivo | fuera del archivo |
|---|---|
| `settings.yaml`, menos lo propio de la máquina: `browser.path`, y `git.worktree_dir` salvo que empiece con `~` | las sesiones, su scrollback, los worktrees, las sesiones pasadas, los mensajes entre sesiones |
| tus entradas de `profiles.yaml` (no el catálogo: cada computadora detecta sus agentes) | `trust.json`, `session.key`, el uso de los planes (`usage-plans.json`), las revisiones de pull requests |
| las instrucciones para los agentes (`instructions/*.md`, con su orden y los proyectos a los que aplican) | Grok Bot y Hermes Agent: su configuración y credenciales se quedan en cada computadora |
| de cada proyecto: nombre, color, ícono, modo de mensajes y ajustes del revisor, su lugar en la lista, su remote `origin` y su carpeta relativa a tu home | |
| los aprendizajes del revisor (pendientes, aprobados y rechazados), por proyecto | |

Las rutas dentro de tu home se escriben como `~/…`, así funcionan aunque el usuario de la otra
computadora se llame distinto.

### Cómo se encuentran los proyectos en la otra computadora

Los proyectos son carpetas, y el mismo repositorio puede estar en otra carpeta en la otra
computadora. Para cada proyecto del archivo, en este orden:

1. la carpeta que le elegiste (**Elegir carpeta…** en la ventana de importar, o
   `--path <nombre|id>=<carpeta>`);
2. un proyecto que ya está en panal cuyo remote `origin` es el mismo repositorio (las URLs
   `https`, `ssh` y `git@host:` de un mismo repositorio cuentan como iguales);
3. la misma carpeta relativa a tu home (`~/Dev/app`), si es un repositorio git con ese remote: se
   agrega a panal;
4. si no, queda como **no encontrado**, y sus ajustes y aprendizajes no se aplican. Elige su
   carpeta e importa de nuevo, o clónalo antes.

Cada proyecto tiene su propio id en cada computadora. La importación traduce los ids del archivo
a los de esta computadora, así las instrucciones limitadas a algunos proyectos y los aprendizajes
quedan en los correctos. Una instrucción limitada a algunos proyectos conserva los encontrados; una
limitada solo a proyectos no encontrados se importa apagada.

### Combinar o reemplazar

Antes de aplicar nada, la importación muestra qué agregaría, cambiaría y quitaría cada parte, y
pregunta cómo aplicar el archivo:

- **Combinar** (lo predeterminado): lo que trae el archivo reemplaza lo mismo aquí (ajuste por
  ajuste, agente por agente, instrucción por instrucción, aprendizaje por aprendizaje); lo que
  solo tiene esta computadora se queda.
- **Reemplazar**: los ajustes, los agentes, las instrucciones y los aprendizajes de los proyectos
  encontrados quedan exactamente como en el archivo. Lo propio de esta máquina (`browser.path`, un
  `git.worktree_dir` fuera de `~`) se queda.

Ninguno quita proyectos de la lista: los proyectos que solo tiene esta computadora se quedan, y
quitar uno queda en tus manos.

`panal config import` pregunta combinar o reemplazar en una terminal; `--mode merge|replace` lo
responde, `--dry-run` solo muestra los cambios y `--yes` aplica sin preguntar.

### Backup

Antes de escribir, la importación copia `settings.yaml`, `profiles.yaml`, `projects.json`,
`instructions/` y `learnings.json` a `~/.config/panal/backups/import-<fecha>/` (con
`PANAL_HOME=/x`: `/x/backups/…`). Para volver atrás, cierra panal y cópialos de vuelta. Las
ventanas abiertas ven la importación al momento.
