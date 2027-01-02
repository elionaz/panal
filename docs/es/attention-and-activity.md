# Atención y actividad

[English](../attention-and-activity.md) · **Español**

Cada sesión tiene un **estado** (qué hace el proceso), una **atención** (por qué te necesita) y
datos de **actividad** (qué está haciendo ahora, cuánto lleva, si parece trabada).

## Estados

| estado | significado |
|---|---|
| `running` | trabajando |
| `waiting_input` | esperando tu respuesta (aprobación, pregunta o señal de la terminal) |
| `idle` | inactivo / turno terminado |
| `exited` | el proceso terminó (estado final) |
| `suspended` | restaurada tras un reinicio del daemon: aún sin proceso, solo su scrollback guardado; reanúdala o descártala (ver [architecture.md](architecture.md#persistencia-y-reanudación)) |

Hay dos fuentes:

- **Heurística** (perfiles `status: heuristic`): salida → `running`; 3 s sin salida (o
  `idle_seconds` del perfil, o `panal daemon --idle`) → `idle`. `waiting_input` no lo termina la
  salida (los spinners siguen pintando), sino lo que escribas. Las respuestas automáticas de la
  terminal (foco, DA, DSR…) no cuentan como escribir.
- **Eventos explícitos** (hooks de los agentes o `panal notify`). En perfiles `status: hooks`, el
  primer evento explícito desactiva la heurística para esa sesión.

## Atención

| campo | |
|---|---|
| `attentionKind` | `permission`, `question`, `done` o `error` (vacío si no te necesita) |
| `attentionMessage` | texto (la orden que pide permiso, la pregunta, el último mensaje…) |
| `attentionAt` | cuándo se levantó |
| `unread` | no la has visto todavía |

- `unread` se borra cuando la sesión está **a la vista** en la app, seleccionada o en cualquier
  panel, con la ventana activa (RPC `session.ack`), al **escribir en
  ella** o con `panal ack <id>`. La excepción es una sesión que sigue esperando una aprobación o
  una respuesta (`waiting_input`): mirarla no la responde, así que sigue marcada hasta que escribas
  en ella o el agente avance.
- Un `idle` explícito tras un turno (hook `Stop` de Claude Code, `agent-turn-complete` de codex,
  `AfterAgent` de Gemini CLI, `session.execution.succeeded` de opencode) es un `done`. El `idle` heurístico **no** avisa: que no haya salida no significa que terminó.

## De dónde salen las señales

Las integraciones solo se aplican a las sesiones que lanza panal. Nunca se tocan
`~/.claude/settings.json`, `~/.codex/config.toml`, `~/.gemini/`, la configuración de opencode,
`~/.cursor/` ni el proyecto (el `config.yaml` de Hermes Agent solo cuando lo conectas, más abajo):
todo va por flags en la línea de comandos, variables de entorno y
archivos generados en `~/.panal/hooks/` (o `$PANAL_HOME/hooks/`). Los hooks llaman a `<ejecutable del daemon> notify --sock <socket>
--from-hook …` con rutas absolutas: la CLI, o el propio ejecutable del `.app` si el daemon lo
arrancó la app.

### Claude Code (`setup_hooks: claude`)

panal genera `hooks/claude-settings.json` y lanza `claude --settings <ese archivo> …`. Los hooks
de `--settings` se **suman** a los tuyos. Timeout de 5 s por hook (3 s para `PreToolUse`).

| hook | efecto |
|---|---|
| `SessionStart` | sin cambio de estado: guarda el `session_id` de Claude para poder reanudar la conversación tras un reinicio del daemon |
| `UserPromptSubmit` | `running`, actividad "Pensando…" y nuevo turno (reinicia el cronómetro) |
| `PreToolUse` | `running` y línea de actividad según la herramienta (ver abajo) |
| `PostToolUse` | `running` |
| `PermissionRequest` | `waiting_input` + `permission`, con un resumen ("Bash: rm -rf node_modules") |
| `Notification` `permission_prompt` | `waiting_input` + `permission` |
| `Notification` `elicitation_dialog`, `elicitation_url_dialog`, `agent_needs_input` | `waiting_input` + `question` |
| `Stop` | `idle` + `done`, con el último mensaje del asistente |
| `StopFailure` | `idle` + `error`, con el detalle del error |

Las demás notificaciones (como el recordatorio `idle_prompt`) se ignoran. `notify --from-hook` no
imprime nada y sale con 0, así que **nunca** emite una decisión de permisos: cada herramienta sigue
el flujo normal de aprobación de Claude.

### codex (`setup_hooks: codex`)

```sh
codex -c 'notify=["<exe>","notify","--sock","<socket>","--from-hook","codex"]' \
      -c 'tui.notifications=["approval-requested","plan-mode-prompt","async-question"]' \
      -c 'tui.notification_method="osc9"' \
      -c 'tui.notification_condition="always"' …
```

- `notify` con `agent-turn-complete` → `idle` + `done` (con el último mensaje).
- Las aprobaciones y preguntas llegan como notificaciones OSC 9 del TUI y las recoge el parser de
  señales de terminal.
- codex no avisa cuando vuelve a trabajar, así que el perfil usa `status: heuristic`.

### Gemini CLI (`setup_hooks: gemini`)

Gemini CLI no tiene flag `--settings`, pero lee su configuración *de sistema* del archivo que indica
`GEMINI_CLI_SYSTEM_SETTINGS_PATH`, y las listas de hooks de todos los niveles de configuración se
**suman**. panal genera `hooks/gemini-settings.json` y lanza `gemini` con esa variable apuntando
ahí. Si existe un archivo de sistema real (`/Library/Application Support/GeminiCli/settings.json`,
`/etc/gemini-cli/settings.json`), se copia dentro del generado para no perder nada. Si no es JSON
puro (tiene comentarios), panal lo deja a cargo y la sesión corre sin hooks.
`GEMINI_CLI_SYSTEM_DEFAULTS_PATH` sigue apuntando al `system-defaults.json` real.

| hook | efecto |
|---|---|
| `SessionStart` | sin cambio de estado: guarda el `session_id` de Gemini (para `gemini --resume <id>`) y el modelo de su transcript; entrega las instrucciones permanentes y la presentación de las otras sesiones |
| `BeforeAgent` | `running`, "Pensando…" y nuevo turno; entrega los mensajes pendientes |
| `BeforeTool` | `running` y línea de actividad (`run_shell_command` → Bash, `write_file`/`replace` → editando…) |
| `AfterTool` | `running` |
| `Notification` `ToolPermission` | `waiting_input` + `permission` ("Shell: rm -rf build", "Edit: main.go") |
| `AfterAgent` | `idle` + `done` con la respuesta; con mensajes pendientes **bloquea** el fin del turno y los entrega como siguiente prompt (como el `Stop` de Claude), nunca dos veces seguidas |

- Gemini solo corre los hooks de configuración en **carpetas de confianza**: en una carpeta que no
  marcaste como de confianza la sesión corre sin ellos (la heurística sigue funcionando).
- Un turno que falla o que cancelas no dispara `AfterAgent`, así que el perfil mantiene `status:
  heuristic`: ese turno vuelve a `idle` cuando la salida se calma.
- Los mensajes de otras sesiones funcionan como con Claude Code (ver [mensajes](messages.md)).

### opencode (`setup_hooks: opencode`)

opencode 2 no tiene hooks de comandos; tiene plugins que corren dentro de su servidor. panal genera
un plugin en `hooks/opencode-plugin/` y lanza `opencode --standalone` con
`OPENCODE_CONFIG_CONTENT={"plugins":[{"package":"<esa carpeta>"}],"instructions":["<archivo>"]}`,
un documento de configuración extra que se combina sobre el tuyo y el del proyecto. `--standalone`
le da a la sesión su propio servidor, que hereda ese entorno (por defecto opencode 2 usa un servicio
compartido en segundo plano, arrancado con su propio entorno). El plugin reenvía estos eventos a
`notify --from-hook opencode`, de a uno y en orden.

| evento | efecto |
|---|---|
| `session.created` | sin cambio de estado: guarda el id de sesión (para `opencode --session <id>`) y el modelo |
| `session.execution.started` | `running`, "Pensando…" y nuevo turno |
| `session.tool.called` | `running` y línea de actividad |
| `permission.asked` | `waiting_input` + `permission` ("bash: rm -rf dist") |
| `form.created` | `waiting_input` + `question` (su título) |
| `permission.replied`, `form.replied`, `form.cancelled` | `running` |
| `session.execution.succeeded` | `idle` + `done` |
| `session.execution.failed` | `idle` + `error`, con el error |
| `session.execution.interrupted` (por ti) | `idle` + `done` ("Interrupted") |
| `session.step.started`, `session.model.selected` | el modelo, cuando cambia |

- Cada turno avisa su fin, así que el perfil usa `status: hooks`.
- Las sesiones de subagentes solo avisan lo que te espera (permisos, preguntas), para la sesión
  principal.
- Las instrucciones permanentes llegan como archivo de instrucciones
  (`hooks/instructions/<proyecto>.md`).
- Requiere opencode 2 o posterior (`opencode --version`); con opencode 1, o si
  `OPENCODE_CONFIG_CONTENT` ya está definida (en tu entorno o en el `env` del perfil), la sesión corre
  sin la integración (el log del daemon dice por qué).
- Los mensajes se entregan como en codex: una línea que le pide correr `panal msg read` cuando
  termina su turno.

### Cursor CLI (`setup_hooks: cursor`)

`cursor-agent --plugin-dir <dir>` carga un plugin local para esa invocación. panal genera uno en
`hooks/cursor-plugin/` (`.cursor-plugin/plugin.json` y `hooks/hooks.json`).

| hook | efecto |
|---|---|
| `sessionStart` | sin cambio de estado: guarda el id del chat (`conversation_id`, para `cursor-agent --resume <id>`) y el modelo; entrega las instrucciones permanentes como `additional_context` (solo en chats nuevos: Cursor no lo corre al reanudar) |
| `preToolUse` | `running` y línea de actividad (`Shell` → Bash, `MCP:<herramienta>`…); no imprime nada, así que nunca responde un permiso |
| `postToolUse`, `postToolUseFailure` | `running` |
| `beforeSubmitPrompt`, `stop` | `running` + nuevo turno / `idle` + `done` o `error`; registrados, pero en cursor-agent 2026.11 la CLI solo los corre desde `~/.cursor/hooks.json` o el del proyecto, no desde plugins |

- Ni el fin de turno ni las aprobaciones llegan a panal, así que el perfil mantiene `status:
  heuristic` y sus patrones de atención para los menús de aprobación de Cursor.

### Hermes Agent (`setup_hooks: hermes`)

Hermes lee hooks de shell solo desde su `config.yaml`, así que no hay nada que pasarle al lanzarlo:
lo conectas una vez y panal agrega ahí sus entradas (ver
[configuration.md](configuration.md#hermes-agent)). El comando no lleva `--sock`: llega al daemon de
la sesión por el `PANAL_SESSION` / `PANAL_SOCK` que tiene toda sesión, y fuera de panal termina al
instante. Hermes le pasa un JSON (`hook_event_name`, `tool_name`, `tool_input`, `session_id`,
`extra`); no imprime nada de vuelta, así que nunca bloquea ni cambia nada.

| hook | efecto |
|---|---|
| `pre_llm_call` | `running` + nuevo turno («Pensando…»); guarda el id de sesión (para `hermes --resume <id>`) y el modelo |
| `pre_tool_call` | `running` y línea de actividad (`terminal` → Bash, `read_file`, `write_file`, `patch`, `search_files`…) |
| `on_human_input_request` | `waiting_input`: `permission` para una aprobación o una contraseña de sudo, `question` para `clarify`, con su texto |
| `on_human_input_resolved` | `running` |
| `post_api_request` | sin cambio de estado: el modelo que respondió y el contexto (tokens de entrada sobre el largo de contexto del modelo) |
| `on_session_end` | `idle` + `done` (`Interrupted` si fue interrumpido), o `error` si el turno falló. Hermes lo dispara después de cada turno, pese a su nombre |

- `status: hooks`: hasta el primer evento de hook (y siempre, si no conectaste Hermes) aplican la
  heurística y el patrón de atención de la línea de aprobación de Hermes.
- Lanzar una sesión de Hermes sin conectar (o cuyos hooks corren otro ejecutable de panal) lo anota
  en `daemon.log`; la sesión corre igual.

### Señales de terminal (cualquier agente)

El parser es agnóstico del agente y no modifica el flujo: los bytes llegan intactos a la terminal.

| señal | |
|---|---|
| BEL suelto | sin mensaje (no cuenta el BEL que cierra un OSC) |
| `OSC 9 ; mensaje` | iTerm2 / Ghostty. `OSC 9;4` es **progreso** (abajo) y nunca pide atención; el resto de subcomandos numéricos de ConEmu se ignoran |
| `OSC 777 ; notify ; título ; cuerpo` | urxvt / foot / Ghostty |
| `OSC 99` | kitty |
| `attention_patterns` | regex del perfil sobre la salida reciente sin ANSI, evaluadas cuando la salida lleva ~300 ms quieta |

Una señal pone la sesión en `waiting_input` con atención `question`, que dura hasta que escribas. En sesiones con hooks solo cuentan mientras el agente está `running` (los
hooks ya informan esperas y finales de turno); si ya hay una atención sin leer, una señal solo
completa su mensaje.

## Comandos para correr

Cuando termina un turno de Claude Code o codex, panal lee en la última respuesta del agente los
comandos de shell que te deja (sus bloques marcados `bash`, `sh`, `zsh`, `shell` o `console`, y los
bloques sin marca en los que cada línea parece un comando; YAML, JSON, código, salida y listas de
archivos quedan fuera; en una transcripción se quitan los prompts `$ ` / `% ` y se saltan las
líneas de salida). Hasta
cinco aparecen en una franja sobre la terminal del agente, **Para correr**:

- **Pegar en shell** escribe el comando en el prompt de una sesión shell de la misma carpeta (el
  worktree del agente, o la carpeta del proyecto): una en su prompt, sin nada corriendo ni escrito,
  o una nueva ahí. Nunca presiona Enter: lo lees y lo corres tú. Varias líneas entran como un solo
  pegado (*bracketed paste*: zsh, bash 5.1+); a una shell sin eso se copian al portapapeles.
- **⧉** lo copia; **×** oculta la franja hasta la próxima respuesta.
- Los comandos que conviene mirar dos veces (`rm -rf`, `sudo`, `git push --force`,
  `git reset --hard`, un `DROP TABLE`, `curl … | sh`) se ven en ámbar. Es solo un aviso: panal no
  ejecuta nada.

La franja se va cuando empieza un turno nuevo (los hooks del agente avisan que trabaja, o tú o un
mensaje le mandan un prompt) o termina la sesión, y no se guarda si el daemon
se reinicia; una respuesta nueva la vuelve a mostrar aunque la hayas ocultado con **×**. Con cualquier agente, selecciona texto en su terminal: **Pegar en shell** aparece en la
esquina de la terminal, o usa ⌘⇧Enter (Ctrl+Shift+Enter en Linux); se quitan los prompts (`$ `,
`❯ `) y la sangría de la pantalla del agente. Se apaga con `ui.suggest_commands: false` (Ajustes →
General → *Comandos para correr*).

## Notificaciones

### Con la app abierta

La app se suscribe al daemon como cliente `ui` y es ella quien notifica:

- Notificación nativa si la ventana no está activa o la sesión no está a la vista (en ningún
  panel). Título `<proyecto> · <nombre>` (el nombre de la sesión, o su perfil); cuerpo, el mensaje o "Necesita tu aprobación", "Está esperando tu
  respuesta", "Terminó", "Terminó con un error" (en el idioma de la app, `ui.language`). Al pulsarla
  se activa la app y se selecciona la sesión.
- Sonido solo en aprobaciones y preguntas (`notify.sound`).
- Badge del Dock con el número de sesiones pendientes y rebote del icono en aprobaciones (si la app
  no está al frente).
- En la sidebar: punto ámbar pulsante, etiqueta (aprobación / pregunta / terminó / error), tooltip
  con el mensaje, contador por proyecto y `panal (N)` en el título de la ventana.
- Al marcar la atención como vista se retira la notificación entregada.

### Con la app cerrada

Cuando ningún cliente `ui` está suscrito, avisa el daemon:

- Si su ejecutable está dentro de un `.app` y el bundle tiene permiso, usa
  `UNUserNotificationCenter`: la notificación sale como **panal**, con su icono y el mismo
  identificador que usa la app (`panal-<sessionId>`). La primera vez pide el permiso.
- El daemon corre como el ejecutable de la app lo arranque quien lo arranque: la app, y también la
  CLI incluida en el `.app` (`Contents/Helpers/panal`, que Homebrew enlaza en tu `PATH`) — su
  arranque automático y `panal daemon [--detach]` ejecutan `panal.app/Contents/MacOS/panal
  daemon` en vez de a sí mismos. Solo una CLI instalada fuera del bundle (`go install`, los
  archivos de la CLI) corre el daemon como ella misma.
- Al pulsarla, el daemon ejecuta `open -a <su .app> [--env PANAL_HOME=…]
  panal://session/<id>`: la app se abre (o se activa) y selecciona esa sesión.
- Si no se pueden usar las notificaciones nativas (el daemon no está en un bundle, no hay permiso o
  falla el envío), lo que pasa depende de `notify.fallback`:
  - `none` (por defecto): la notificación no se muestra; `daemon.log` lo dice, con el motivo, una
    vez.
  - `osascript`: se envía con `osascript` (`display notification`). macOS la atribuye a *Editor de
    Scripts* y pulsarla abre Editor de Scripts, no panal. La app aplica el mismo ajuste a sus
    propias notificaciones (*Ajustes → Notificaciones → Alternativa con AppleScript*).
- `PANAL_NOTIFY=off` en el entorno de la app o del daemon desactiva todas las notificaciones de
  escritorio (nativas y alternativa), diga lo que diga `settings.yaml`: para instancias de prueba y
  demos (ver [development.md](development.md#probar-sin-tocar-tu-instalación)).
- Nada de esto bloquea el daemon: el envío nativo tiene un límite de ~3 s y `osascript` de 5 s.
- `daemon.log` registra cada aviso (`notifier=native` u `osascript`), los descartados
  (`notifications not shown`, con el motivo) y los clics (`notification clicked`).

### Permiso de notificaciones

La primera vez que abras el `.app` macOS pregunta si permites notificaciones. Si lo rechazaste:
*Ajustes del Sistema → Notificaciones → panal* → "Permitir notificaciones" (y estilo "Alertas"
si quieres que se queden en pantalla). Con `notify.fallback: osascript`, esas notificaciones se
controlan en *Notificaciones → Editor de Scripts*.

**Ajustes → Notificaciones** muestra ese permiso arriba (permitido, no permitido, aún sin
preguntar), con **Pedir a macOS** mientras no ha preguntado, **Abrir Ajustes del Sistema** en la
entrada de panal y **Enviar una notificación de prueba**, que muestra una al momento y dice por
qué cuando no puede. La app vuelve a leer el permiso al volver de Ajustes del Sistema y antes de una
notificación que tuvo que descartar (como mucho cada 30 segundos), así que un permiso dado después de abrirla se aplica sin
reiniciarla.

### Esquema de URL

`panal://session/<id>` abre la app en esa sesión. Está registrado en `CFBundleURLTypes` (vía
`protocols` en `app/wails.json`) y la app lo recibe con `mac.Options.OnUrlOpen`; si la app no estaba
abierta, selecciona la sesión al terminar de cargar.

## Actividad

Cada sesión lleva, en `session.list` y en los eventos:

| campo | |
|---|---|
| `activity`, `activityAt`, `activitySource` | línea de actividad y su origen: `hook` u `output` |
| `turnStartedAt`, `turnEndedAt` | inicio del turno actual (o último) y su fin (al pasar a `idle`/`exited`) |
| `lastOutputAt`, `lastEventAt` | última salida del PTY y último evento explícito |
| `stalled`, `stalledAt` | el turno parece trabado (es una marca, no un estado) |
| `progress` | `{state: normal\|error\|indeterminate\|paused, value: 0-100}` |

### Línea de actividad

- **Claude Code** (hook `PreToolUse`): `Edit`/`Write`/`MultiEdit`/`NotebookEdit` → "Editando
  main.go", `Read` → "Leyendo go.mod", `Bash` → "Bash: <comando, ~60 caracteres>", `Grep`/`Glob` →
  "Buscando <patrón>", `WebFetch` → "Web: <host>", `WebSearch` → "Web: <consulta>", `Task`/`Agent` →
  "Subagente: <descripción>", `TodoWrite` → "Actualizando tareas", `mcp__srv__tool` → "MCP:
  srv.tool"; cualquier otra, su nombre. Con hooks, la salida nunca fija la actividad,
  ni siquiera antes del primer hook, así que la barra de estado de Claude Code (una HUD) no aparece
  como actividad. El daemon manda
  `activityKind` (`thinking`, `edit`, `read`, `bash`, `search`, `web`, `subagent`, `todo`, `mcp`,
  `tool`) y `activityTarget` junto al texto `activity` en inglés, y la app lo muestra en su idioma
  (los textos de arriba son los de la interfaz en español).
- **Resto de agentes**: la última línea con contenido de la salida (sin ANSI), recortada. Un CR que
  redibuja la línea se queda con su última versión. Se ignoran líneas solo de spinner o de dibujo de
  cajas, con menos de dos letras o dígitos, o que parecen el **prompt de la shell** (cortas y
  terminadas en `$ % # > ❯ ➜` en las formas típicas, o empezando por `usuario@host`), así que en una
  shell ves la última salida y no `usuario@mac ~ %`. En TUIs que redibujan la pantalla (opencode,
  codex…) es la última línea que pintaron, que no siempre es la más informativa.
- `panal notify --activity "texto"` también la fija (como `hook`).
- El daemon emite `session.activity` agrupado: como mucho uno cada 500 ms por sesión (siempre con el
  último valor), más un latido cada 5 s mientras haya salida.

### Cronómetros

`turnStartedAt` se fija al pasar a `running` desde `idle` (o al responder tú a una espera detectada
por la terminal) y en cada `UserPromptSubmit`; una aprobación (espera explícita → `running`)
continúa el mismo turno. La app muestra "trabajando 4m 12s", "última salida hace 12s" (a partir de
10 s) y, en reposo, "terminó en 6m", a la derecha de la primera línea de la sesión en la barra
lateral.

### «¿Trabado?»

Si un turno abierto **por un hook** (`running` explícito) pasa `activity.stall_seconds` (180 por
defecto) sin salida y sin eventos, la sesión se marca `stalled` (evento `session.activity` con
`stallRaised: true`) y la app lo muestra en naranja: "¿trabado? sin actividad hace 5m". Se borra con
cualquier salida o evento.

- Con `notify.notify_on_stall` se envía una notificación de tipo `stall`: sin sonido, sin rebote
  del Dock, no cuenta en el badge ni como pendiente. Con la app cerrada va por el mismo camino que
  el resto de avisos del daemon.
- Las sesiones heurísticas no tienen "turno abierto" (3 s sin salida ya es `idle`), así que nunca
  se marcan.
- El spinner de Claude Code redibuja cada segundo mientras trabaja y eso cuenta como salida: en
  Claude el aviso detecta sobre todo cuelgues completos (proceso parado, terminal congelada), no una
  herramienta lenta.

### Modo de permisos

Lo que una sesión puede hacer sin preguntarte, leído de los flags con que se lanzó (los `args` del
perfil): **auto-aprueba** (corre comandos y edita archivos sin preguntar), **auto-edición** (edita
sin preguntar, pregunta por los comandos) o **plan** (solo lectura). La barra de título lo muestra
como chip, la fila de la barra lateral lleva un ⚠ con auto-aprueba, y los tooltips muestran la línea
de comando completa.

| agente | auto-aprueba | auto-edición | plan |
|---|---|---|---|
| Claude Code | `--dangerously-skip-permissions`, `--permission-mode bypassPermissions` | `--permission-mode acceptEdits` | `--permission-mode plan` |
| codex | `--dangerously-bypass-approvals-and-sandbox`, `--yolo`, `-a never`, `-s danger-full-access` | `--full-auto` | `-s read-only` |
| Gemini, Qwen | `--yolo`, `-y`, `--approval-mode yolo` | `--approval-mode auto_edit` | `--approval-mode plan` |
| Cursor | `--force`, `-f` | | |
| Copilot | `--allow-all-tools`, `--allow-all`, `--yolo` | | |
| Amp | `--dangerously-allow-all` | | |
| Crush | `--yolo`, `-y` | | |
| Kiro | `--trust-all-tools` | | |
| Aider | `--yes-always` | | |

Refleja solo el lanzamiento: un modo que se cambie después dentro del agente (Shift+Tab en Claude
Code) no se ve.

### Modelo

La barra de título de la sesión muestra el modelo del agente junto a su nombre (*Opus 5.5*; el id
completo en el tooltip). Su fila en la barra lateral muestra en cambio la marca del agente (Claude
Code, opencode, Codex y Gemini CLI tienen la suya; los demás agentes, su inicial), con el agente y
su modelo en el tooltip (*Claude Code · Opus 5.5*); las shells no muestran ninguna. Claude Code lo informa con sus hooks: el `model` del payload
del hook cuando lo trae, y si no, el modelo del último mensaje del asistente en el transcript de la
sesión (leído desde el final, como mucho 256 KiB, al empezar la sesión, en cada prompt y al terminar
cada turno), así que `/model` se ve en el siguiente turno. Los demás agentes solo muestran uno si su
línea de comandos lo nombra (`--model X`, `-m X`, `--model=X` o `-c model=X` de codex en los `args`
del perfil). Se conserva entre reinicios del daemon.

### Progreso

`OSC 9 ; 4 ; st ; pr` (ConEmu / Windows Terminal / Ghostty; `st`: 0 borra, 1 normal, 2 error, 3
indeterminado, 4 pausa; `pr`: 0-100) se muestra como una barra fina bajo la fila de la sesión y
arriba del panel de terminal. Nunca levanta atención.

### Vista general (⌘0)

El botón ▦ de la cabecera de la sidebar (o ⌘0) abre una rejilla con las sesiones activas de todos
los proyectos (sin las que terminaron), y cada tarjeta dice su proyecto. El ▦ de cada proyecto
muestra solo las sesiones de ese proyecto, también las que terminaron, con un interruptor para ver
las sesiones activas de todos. **solo activas** deja las sesiones que te necesitan (una aprobación,
una pregunta, un turno terminado que no viste) o están trabajando, y saca las que esperan, las
suspendidas y las que terminaron; la app lo recuerda. Cada tarjeta muestra el perfil, estado, atención,
actividad, cronómetros, progreso, rama y las últimas 8 líneas de salida en texto plano (RPC
`session.tail`, refrescadas al llegar eventos y como mucho cada 1,5 s por sesión). Pulsar una
tarjeta abre la sesión; Esc o ⌘0 la cierran.

### Me necesita

**Me necesita**, debajo de la vista general en la barra lateral (con cuántas cosas esperan), junta
de todos los proyectos lo que te toca:

- **Agentes esperando**: primero las sesiones que piden una aprobación o una respuesta, después los
  turnos terminados y los errores que no viste. Pulsar una la abre.
- **Pull requests para arreglar**: los pull requests abiertos de panal (la rama de una sesión o
  worktree, o uno que panal revisó) con checks en rojo, conflictos o cambios pedidos (en el
  servidor, o por el revisor de panal en el commit del pull request). **Corregir** manda lo que
  encontró el revisor a un agente; **Abrir** va a los cambios de la sesión (o del worktree).
- **Listos para mergear**: no son borrador, checks en verde (o sin checks), nada los bloquea en el
  servidor, no piden revisión, y la revisión de panal, si hubo, los aprobó en su commit.
  **Mergear…** abre los cambios, donde se mergea el pull request.

Los pull requests con checks corriendo, o que el revisor de panal está revisando o va a revisar,
esperan hasta que te toque. Los de
otras personas siguen en los [pull requests del proyecto](worktrees.md#pull-requests-del-proyecto).
↻ vuelve a preguntar a los servidores de código; si no, la lista sigue el refresco de 2 minutos. Esc
la cierra.

Cada sesión con un pull request muestra su **etapa** en la segunda línea: `PR #12` (abierto, nada
para ti todavía), `✗ arreglar`, `⧗ revisión` (el revisor de panal lo está revisando, o lo hará:
todavía no se mergea), `✓ listo` o `mergeado`; el tooltip dice por qué, y pulsarla abre
los cambios de la sesión.
