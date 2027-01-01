# Roles

*[English](../roles.md)*

Un **rol** es un agente con una tarea fija que panal pone a trabajar por su cuenta en un momento de
la vida de un pull request: falló el CI, se abrió el pull request, el revisor lo aprobó, se
mergeó. Los roles de un proyecto se escriben en el `.panal.yaml` de su repositorio; panal vigila
los pull requests del proyecto (como hace el [revisor
automático](worktrees.md#revisiones-automáticas)) y le da su tarea a cada rol cuando llega su
momento.

Los roles trabajan con los agentes que ya usas (un perfil: tu plan de Claude, Codex, opencode…, sin
API key), hacen push a la rama del pull request por su cuenta y pasan por las mismas [compuertas del
flujo](worktrees.md#bloquear-merges-sin-la-aprobación-del-revisor) que todos: nada de lo que suben
se mergea antes de que el revisor lo apruebe.

## Cómo se escriben

```yaml
# .panal.yaml, en la raíz del repositorio
version: 1
roles:
  - name: ci-fixer
    on: ci-failed
    task: |
      Lee el log del check que falló (gh run view --log-failed), arregla la causa, vuelve a correr
      los checks y haz push a la rama del pull request.
  - name: changelog
    on: pr-opened
    agent: claude
    task: Agrega la entrada de este pull request a CHANGELOG.md (Unreleased) si no la tiene, y haz push.
    attempts: 1
```

- **`name`**: cómo lo llaman tú y panal (letras, dígitos, `-`; único en el archivo).
- **`on`**: su momento, uno de:
  - `ci-failed`: falló un check del último commit del pull request (el `panal/review` de panal no
    cuenta: una revisión que pide cambios va a la sesión o al
    [corrector](worktrees.md#corregir-pull-requests-en-los-que-no-trabaja-ninguna-sesión));
  - `pr-opened`: el pull request está abierto (listo o borrador) y el rol no corrió en él;
  - `review-approved`: el revisor de panal aprobó el último commit;
  - `pr-merged`: el pull request se mergeó (el rol trabaja sobre el commit nuevo de la rama base, en
    un worktree propio, y sus cambios van a una rama y un pull request nuevos).
- **`task`**: lo que tiene que hacer, con tus palabras. panal agrega lo que sabe: el pull request
  (número, título, link, rama, base), los nombres de los checks que fallaron en `ci-failed`, y cómo
  terminar (abajo).
- **`agent`** (opcional): el perfil que lo corre. Por defecto, el agente de la sesión del pull
  request; sin ella, el agente del revisor.
- **`attempts`** (opcional, 2 por defecto, como mucho 5): cuántas veces puede correr el rol en un
  pull request. El momento cuenta una vez por commit: que el CI vuelva a fallar en el mismo commit
  no lo lanza dos veces.

Un `.panal.yaml` sin `roles` no tiene ninguno; un rol inválido (`on` desconocido, sin `task`, un
`name` repetido) se deja fuera y se muestra así en Ajustes; los demás funcionan.

## Confianza

Un repositorio puede traer cualquier rol, y un rol corre un agente que hace push: por eso panal
corre los roles de un proyecto solo cuando confiaste en ellos, como el comando `setup` de los
worktrees. **Ajustes → Agentes → Roles** muestra los roles de cada proyecto y **Confiar**; desde la
CLI, `panal role trust <proyecto>`. Cualquier cambio a los roles de `.panal.yaml` (una tarea, un rol
nuevo) vuelve a preguntar; mientras tanto esperan, y Ajustes los muestra
*sin confianza*.

## Dónde trabaja

Cuando llega el momento de un rol en un pull request:

- **La sesión del pull request está viva** (el agente que trabajó en él está abierto): la tarea le
  llega a esa sesión como [mensaje](messages.md), de panal, y la hace ella. No se lanza un segundo
  agente en la misma rama: git deja una rama en un solo worktree, y dos agentes se pisarían los
  push.
- **Ninguna sesión viva trabaja en él**: panal lanza el agente del rol en el worktree del pull
  request (o en uno nuevo sobre su rama), con el nombre del rol (`ci-fixer #42`). En el sidebar
  cuelga de la sesión cuyo pull request es, con su propia marca, como el revisor. Es una sesión de
  panal, no de un bot: no ocupa ninguno de los lugares de los bots aprobados solos.
- `pr-merged` siempre lanza su propia sesión (la rama ya no existe).
- Solo en los pull requests de panal (la rama de una de sus sesiones o worktrees, o uno que miró su
  revisor), nunca en uno de un fork; un rol a la vez en un pull request (el siguiente espera a que
  termine la sesión del rol). Una tarea enviada como mensaje necesita los mensajes activos
  (Ajustes → Mensajes).

## Cómo termina, y la regla para la próxima

La tarea termina con:

```sh
panal role done --summary "<qué hizo>" [--learning "<una regla para que no vuelva a pasar>"]... [--topic git|code]
```

- El resumen queda en el historial del rol (Ajustes, y `panal role list <proyecto>`) y, cuando el
  rol corrió como sesión propia, panal la cierra.
- Un **aprendizaje** es una regla general para todos los agentes del proyecto ("corre `gofmt -l .`
  antes de cada push"): la lección del fallo, no su arreglo. Va a los
  [aprendizajes](worktrees.md#aprendizajes) del proyecto, como los del revisor: con aprobación por
  defecto (lo aceptas, editas o rechazas en Ajustes o con `panal learnings`), y después lo recibe
  cada sesión nueva del proyecto. `--topic` dice de qué trata (git: ramas, commits, push; code:
  cómo se escribe y se comprueba el código) y se muestra a su lado.

## Cuando se rinde

Después de sus `attempts` en un pull request, el rol se detiene ahí si su momento sigue y no está
resuelto (el CI falla en un commit que no arregló, o su último intento falló). Un intento falla
cuando su agente no pudo arrancar, o terminó sin `panal role done` (su sesión salió o se cerró, o la
sesión a la que fue el mensaje ya no está, el pull request se cerró antes, o pasaron 6 horas sin
reporte; que su propio push mueva el head no lo termina). Un rol que hizo su tarea
no se rinde porque su momento siga (un pull request de `pr-opened` sigue abierto). Entonces panal te
avisa, el pull request aparece en **Needs me** como uno por arreglar
(*ci-fixer se rindió*; su marca en el sidebar también lo dice) y Ajustes muestra las corridas con
sus resúmenes. Vuelve a correr en ese pull request solo si lo liberas (**Reintentar ci-fixer** en
Needs me, o `panal role retry <proyecto> <número> <rol>`).

## Desde la CLI

```sh
panal role list [--json] <proyecto>          # los roles, si tienen confianza, y sus corridas recientes
panal role trust <proyecto>                  # confiar en los roles que hay ahora en .panal.yaml
panal role retry <proyecto> <número> <rol>   # correr otra vez donde se rindió
panal role done --summary TEXTO [--learning TEXTO]... [--topic git|code]   # el último paso de un rol
```
