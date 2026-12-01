# Plan de upgrade a claudio v2 con funciones de betools

**Preparado por:** Matías Machado (con Claude Code)
**Audiencia:** autor de claudio · experto en Go, Bubble Tea y Claude Code
**Destino:** repo interno
**Tipo:** propuesta
**Fecha:** 2026-11-30
**Versiones:** betools 0.20.6 (commit `f776985`), claudio rama `fix/resume-cwd-bucket` (commit `4518eb7`), Claude Code 2.1.332
**Estado:** aprobado con recorte el 2026-11-30: las variables de la fase 3 y la fase 6 (tmux) quedan fuera de v2. El orden de desarrollo vigente está en `PLAN-V2-EJECUCION.md`

## Resumen

betools es una aplicación de escritorio (Electron, React, TypeScript) que ejecuta cada sesión de Claude Code dentro de un pty propio. claudio es una TUI (Go, Bubble Tea) que lista las sesiones y las abre en una terminal externa. Esa diferencia decide qué se puede integrar.

- De las 20 funciones relevadas, 11 se integran sin cambiar la arquitectura de claudio, 4 requieren un backend tmux y 5 se descartan.
- El plan tiene ocho fases. Las fases 0 a 5 y la 7 suman entre 15 y 21 días de trabajo (estimación). La fase 6 (tmux) suma 5 días o más y puede quedar para v2.1.
- La fase 0 es obligatoria: `internal/tui/sessions.go` tiene 3.718 líneas sin pruebas y todas las funciones nuevas pasan por ese archivo.
- El primer cambio de código es un subcomando `claudio run`, que reemplaza al script bash de `internal/terminal/spawn.go`. Estado, variables, títulos y handoff dependen de él.
- betools no declara licencia. Su código no se puede copiar sin permiso del autor; el plan reimplementa en Go a partir del comportamiento documentado.

## Funciones de betools

Fuente: `README.md`, `PLAN.md` y `src/` de <https://github.com/BautistaTosolini/betools> en el commit `f776985`.

| Función | Mecanismo | Destino |
|---|---|---|
| Estado por sesión (trabajando, espera respuesta, terminó) | Hooks pasados con `--settings`; cada hook agrega una palabra a un archivo de estado | Fase 1 |
| Notificaciones del sistema | Disparadas por el cambio de estado | Fase 1 |
| Tickets de Jira en el título | Formato `<TICKET> [<TICKET>…] <resumen>`, leído de `~/.claude/tab-titles/<id>` | Fase 2 |
| Título sincronizado con `claude --resume` | Agrega líneas `custom-title` y `agent-name` al JSONL | Fase 2 |
| Variables por carpeta y por sesión | Tres tipos: visible, cifrada local, referencia a Secrets Manager o SSM | Fase 3 |
| Comandos guardados | Globales o por carpeta; se ejecutan con las variables de la sesión | Fase 3 |
| Artefactos | `tool_use` de `Write`, `Edit`, `MultiEdit`, `NotebookEdit` en el JSONL | Fase 4 |
| Tokens del día | Suma de `message.usage` por `message.id` con fecha de hoy | Fase 4 |
| Vista Rendered de la conversación | Parser del JSONL + Markdown | Fase 4, solo lectura |
| Búsqueda con Ctrl+F | Sobre los mensajes cargados | Fase 4 |
| Continuar en sesión nueva (handoff) | La sesión origen redacta el contexto; la nueva lo recibe como primer mensaje | Fase 5 |
| Remote Control | `--remote-control "<título>"` al lanzar | Fase 1, opcional |
| Limpieza de variables heredadas | Elimina `CLAUDE_CODE_CHILD_SESSION` y otras antes de lanzar | Fase 0 |
| Pruebas con `claude` falso | `test/e2e/fake-claude.mjs` y pantallas reales como fixtures | Fase 0 |
| Paquetes deb, rpm, pacman, AppImage | electron-builder | Fase 7 |
| Sesiones en una ventana, restauradas al reiniciar | Un pty por sesión, `claude --resume` diferido | Fase 6 (tmux) |
| Terminal por sesión con sus variables | Segundo pty con `$SHELL -l` | Fase 6 (tmux) |
| Envío de texto a una sesión activa | Escritura en el pty | Fase 6 (tmux) |
| Carpetas con color y varias rutas | `folders` con `extraPaths` | Fase 2 (color); las rutas ya existen como `members` |
| Permisos, menús y paneles en Rendered | Lectura de la pantalla de xterm | Descartada |

Descartadas, con motivo:

- **Menús y paneles:** betools los reconstruye leyendo la pantalla del TUI de Claude Code, y su `PLAN.md` advierte que el parser deja de reconocerlos si el formato cambia. En claudio la sesión ya corre en una terminal real.
- **Editor Markdown:** depende de TipTap y del DOM. claudio abre el archivo con `$EDITOR`.
- **Zoom, borradores, autocompletado de `/`:** pertenecen a la interfaz gráfica; la terminal y el CLI ya los cubren.
- **Versión web para Raspberry Pi:** producto distinto, sin autenticación por decisión de su autor.
- **Bandeja y autostart:** no aplican a una TUI.

## Estado actual de claudio

- 7.142 líneas de Go; el 52 % está en `internal/tui/sessions.go`.
- `terminal.Spawn` genera un script bash y lo pasa como argumento a la terminal. No pasa `--settings`, ni variables, ni `--session-id`.
- La interfaz `backend.Backend` y el registro existen (fases R1 y R2 del `BACKLOG.md`); la TUI todavía llama a `claudefs`, `statusline` y `mover` de forma directa.
- `claudio init` ya modifica `~/.claude/settings.json` para instalar el status line, con respaldo.
- Hay cambios sin commitear en `internal/domain/group.go`, `internal/metadata/store.go` e `internal/tui/sessions.go` (campo `members`), más `group_test.go` sin seguimiento.

## Problemas

1. **`sessions.go` sin red de pruebas.** El `BACKLOG.md` ya marca las pruebas golden como requisito de R3. Agregar siete funciones antes de dividir el archivo multiplica el riesgo de regresión. Alternativa descartada: sumar las funciones primero y dividir después; ahorra tres días al inicio y deja cada fase posterior sin verificación.
2. **Secretos en el lanzamiento.** No pueden ir en el script: el script viaja como argumento de la terminal y los argumentos se leen en `/proc/<pid>/cmdline`. Tampoco alcanza con el entorno del proceso hijo: una terminal con proceso servidor (por ejemplo `gnome-terminal`) puede no propagar el entorno del cliente; este punto no está verificado por emulador. Solución: `claudio run <id>` resuelve las variables dentro de la terminal y luego ejecuta `claude`.
3. **Protección parcial de secretos.** betools bloquea `env` y `printenv` con `permissions.deny` y agrega una instrucción al prompt; su `PLAN.md` aclara que no impide un `echo $VAR`. claudio hereda el mismo límite. Las credenciales de clientes van solo como referencia a Secrets Manager o SSM, nunca cifradas en el equipo.
4. **Formato JSONL no estable.** Títulos, artefactos y handoff dependen de un formato interno de Claude Code. Cada parser nuevo va aislado en el backend y tolera campos desconocidos.
5. **Escritura sobre transcripts.** La sincronización de título agrega líneas al JSONL. claudio hoy rechaza toda operación sobre sesiones activas; hay que definir si esta escritura es la excepción (betools la hace) o si se difiere hasta que la sesión termine. Propuesta: diferir.
6. **Handoff sin pty.** betools escribe el pedido en la sesión activa. claudio no puede; la alternativa es `claude -p --resume <id> --fork-session`, que existe en la versión 2.1.332 según `claude --help`. Falta medir cuánto tarda y cuánto consume sobre una sesión larga.

## Fases

Las duraciones son estimaciones para una persona.

### Fase 0 — Base (3 a 4 días)

- Commit de los cambios pendientes de la rama actual.
- `claude` falso para pruebas y fixtures anonimizados en `testdata/claude/`; pruebas golden de `ListSessions` y `ParseSummary`.
- División de `sessions.go` por modo de vista (grupos, detalle, mover, nuevo, papelera, roadmap) y fase R3: la TUI consume `backend.Registry`.
- Subcomando `claudio run [--session <id>] [--cwd <dir>]`: arma argumentos, elimina las variables `CLAUDE_CODE_*` de sesión heredadas y ejecuta `claude`. `buildScript` queda reducido a invocarlo.
- Sesiones nuevas con `--session-id <uuid>` y `--name`, para conocer el ID desde el inicio.

Validación: `go test ./...` en verde y `:new` más Enter sobre una sesión funcionan igual que antes.

### Fase 1 — Estado y notificaciones (2 días)

- Hooks `SessionStart`, `UserPromptSubmit`, `PostToolUse`, `Notification` y `Stop` que escriben en `~/.cache/claudio/status/<id>.status`.
- Columna de estado en la lista y en el panel de destacadas.
- `notify-send` cuando una sesión pasa a espera o a terminada.
- Opción `[claude] remote_control = true` que agrega `--remote-control`.

### Fase 2 — Títulos, tickets y color (2 días)

- Lectura de `~/.claude/tab-titles/<id>`; tickets como etiquetas en la fila.
- `:title <texto>` escribe ese archivo y las líneas `custom-title` y `agent-name`.
- Color por grupo en `projects.toml`.

claudio y betools quedan interoperables en la misma máquina: comparten `tab-titles` y `handoffs`.

### Fase 3 — Variables y comandos (4 a 5 días)

- Esquema v2 de `projects.toml`: `env` por proyecto y por sesión, con `kind = "plain" | "local" | "aws-sm" | "aws-ssm"`. La sesión tiene precedencia sobre el proyecto.
- `claudio run` resuelve los valores: `aws ssm get-parameter --with-decryption` y `aws secretsmanager get-secret-value` con el perfil de la referencia.
- Tipo `local` sobre el keyring del sistema (Secret Service). La biblioteca de Go está sin elegir.
- `--append-system-prompt` y `permissions.deny` cuando la sesión tiene secretos.
- `:env` (vista y edición) y `:cmd` (comandos globales o por proyecto, ejecutados en una terminal nueva con las variables).

### Fase 4 — Artefactos, visor y uso (3 a 4 días)

- Parser de artefactos en el backend; `:artifacts` lista los archivos de la sesión, Enter abre con `xdg-open` o `$EDITOR`.
- `:view`: conversación en solo lectura, con búsqueda mediante `/`. Cubre el ítem "Drill-down session detail" del backlog.
- Tokens del día en el banner, por `message.id`. Cubre "Per-turn timestamps".

### Fase 5 — Handoff (2 a 3 días)

- `:handoff <foco>` ejecuta `claude -p --resume <id> --fork-session` con el pedido de handoff, guarda la respuesta en `~/.claude/handoffs/<id nuevo>.md` y abre una sesión nueva con ese texto como primer mensaje.
- Hereda las variables del proyecto, no las de la sesión.
- El título de la sesión nueva sale de la línea `Title:` de la respuesta.

### Fase 6 — Backend tmux (5 días o más, opcional)

- Una sesión de tmux por sesión de Claude; Enter sobre una sesión activa la enfoca en lugar de rechazar.
- Restauración tras reinicio, terminal por sesión y envío de texto (`tmux send-keys`) para handoff sobre sesiones activas.
- Reemplaza el ítem "Focus the existing terminal window" del backlog.

### Fase 7 — Distribución (1 a 2 días)

- CI con `go test`, `go vet` y build; binarios para linux/amd64 y linux/arm64.
- Paquetes deb y rpm además del AUR. La herramienta de empaquetado está sin elegir.

## Pendientes

- 🟡 **Alcance de los hooks:** globales en `~/.claude/settings.json` (cubren sesiones abiertas fuera de claudio, igual que el status line actual) o por `--settings` solo en las sesiones que lanza claudio (no tocan la configuración global; es lo que hace betools). Propuesta: globales, instalados por `claudio init` con respaldo. Bloquea la fase 1.
- 🟡 **tmux en v2 o en v2.1.** Propuesta: v2.1. Bloquea la fase 6 y el handoff sobre sesiones activas.
- 🟡 **Permiso del autor de betools** para reutilizar textos (prompt de handoff, lista `ENV_DUMP_DENY`) y acordar los formatos compartidos. Bloquea las fases 3 y 5 si se quiere copiar en lugar de reescribir.
- 🟡 **Biblioteca de keyring y herramienta de empaquetado.** Sin fuente verificada en este análisis. Bloquean el tipo `local` de la fase 3 y la fase 7.
- 🟡 **Medición del handoff con `--fork-session`** sobre una sesión larga. Bloquea la fase 5.
