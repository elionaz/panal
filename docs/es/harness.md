# panal y el harness de tus agentes

Un agente es un modelo más su **harness**: las instrucciones que lee (`AGENTS.md`, `CLAUDE.md`),
sus herramientas y servidores MCP, los hooks, los permisos y los checks que le dicen cuándo se
equivocó. Claude Code, codex, opencode, Gemini CLI, Cursor y los demás traen cada uno su harness.

panal no es otro harness ni reemplaza al tuyo. Corre los harnesses que ya usas **lado a lado**, cada
uno en su lugar, y suma lo que una CLI de agente sola no tiene: varios agentes en un proyecto a la
vez, un entorno aislado para cada uno, una forma de hablar entre ellos y tu revisión antes de
mergear. La configuración de tus agentes no se toca: todo lo que agrega panal se pasa en cada
invocación.

| parte del harness | lo que agrega panal | detalles |
|---|---|---|
| el agente | cualquier CLI: un catálogo de agentes conocidos y tus propios perfiles | [configuration.md](configuration.md#agentes-catálogo-y-detección) |
| estado y atención | hooks para Claude Code, codex, opencode, Gemini CLI y Cursor; señales de terminal para el resto | [attention-and-activity.md](attention-and-activity.md) |
| instrucciones | instrucciones por tema, que reciben los cinco agentes de arriba | [configuration.md](configuration.md#instrucciones-para-los-agentes) |
| herramientas | el servidor MCP de panal (peers, mensajes, wait, estado, sesiones pasadas) y un Chrome propio por sesión | [mcp.md](mcp.md), [configuration.md](configuration.md#navegador-para-los-agentes) |
| entorno | un worktree de git por sesión, archivos copiados y un comando de setup en él, un puerto por sesión | [worktrees.md](worktrees.md) |
| varios agentes | mensajes entre sesiones, seguir el trabajo de una sesión con otro agente | [messages.md](messages.md), [worktrees.md](worktrees.md#continuar-con-otro-agente) |
| revisión | el diff con notas en sus líneas que se envían al agente, y también los checks y comentarios del pull request; otro agente que revisa cada pull request, a mano o solo, y sus aprendizajes guardados como instrucciones | [worktrees.md](worktrees.md#notas-para-el-agente), [worktrees.md](worktrees.md#revisión-por-otro-agente) |
| memoria | las sesiones pasadas se guardan y se pueden buscar, tú y los agentes | [configuration.md](configuration.md#sesiones-pasadas) |

## Instrucciones para todos los agentes

Muchos repositorios terminan con instrucciones para más de un agente. Dos lugares, para dos tipos
de reglas:

- **El `AGENTS.md` (o `CLAUDE.md`) del repositorio**: las reglas que comparte tu equipo (cómo
  compilar, testear y lintear, convenciones). Súbelo al repo; todo agente que lo lea recibe el
  mismo texto en cada worktree, porque un worktree es un checkout del repositorio.
- **Las instrucciones de panal** (*Ajustes → Instrucciones*): tus propias reglas, fuera del
  repositorio ("nunca hagas force-push", "usa pnpm"). Cada tema se carga siempre o a pedido, en
  todos los proyectos o solo en algunos, y llega a Claude Code, codex, opencode, Gemini CLI y Cursor
  por la integración de cada uno. *Ajustes → Instrucciones* muestra el texto exacto que recibe una
  sesión.

Mantén los dos cortos y concretos: una regla que nació de un error que un agente cometió de verdad
vale más que una lista larga.

## Un entorno por agente

Dos agentes en una carpeta editan los mismos archivos, y dos servidores de desarrollo quieren el
mismo puerto. Una sesión en worktree tiene su propio checkout en su propia rama, y un `.panal.yaml`
en la raíz del repositorio lo prepara:

```yaml
worktree:
  copy: [.env, .env.local]   # desde la carpeta principal
  setup: npm install         # corre en el worktree nuevo antes de que arranque el agente
ports:
  base: 3000                 # cada sesión recibe su propio puerto desde aquí
  env: [PORT]                # se fija a ese puerto, además de PANAL_PORT
```

`setup` corre solo cuando confiaste en él, en la terminal de la sesión y dentro del worktree nuevo,
así que también puede preparar recursos por worktree: ver
[Una base de datos por worktree](worktrees.md#una-base-de-datos-por-worktree) y
[Preparar los worktrees nuevos](worktrees.md#preparar-los-worktrees-nuevos). Cada sesión tiene además su propio Chrome (`PANAL_BROWSER_URL`), así que un agente que prueba una
app web nunca toca el tuyo.

## Feedback para el agente

Un agente trabaja mejor cuando se entera de sus errores. En panal:

- las notas que dejas en líneas de su diff le llegan como un solo mensaje, con archivo, línea y código;
- los checks que fallan y los comentarios de revisión de un pull request se le pueden enviar desde
  **Cambios**;
- otra sesión (un segundo agente que revisa el trabajo, por ejemplo) le puede escribir directamente;
- un agente revisor puede revisar su pull request ([a mano o en cada push](worktrees.md#revisión-por-otro-agente)),
  mandarle los cambios a hacer y proponer aprendizajes que, una vez guardados, recibe cada sesión
  nueva del proyecto ([Aprendizajes](worktrees.md#aprendizajes)).

Los checks que corren en cada cambio (tests, linters, tipos) son parte del harness de tu agente:
sus hooks, o las instrucciones que le dicen qué comandos correr. panal arranca el agente con sus
propios hooks intactos.

## Lo que panal no hace

- No pone al agente en un sandbox: el agente corre como tú, con tus permisos, en su carpeta. Usa
  los modos de permisos o el sandbox de tu agente (panal muestra el modo de permisos de Claude Code
  en la sesión).
- No elige modelos ni enruta prompts: cada CLI de agente habla con su propio proveedor.
- Nunca edita los archivos de configuración de tus agentes.
