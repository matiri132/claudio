# Ejecución de claudio v2 en paralelo con agentes

**Preparado por:** Matías Machado (con Claude Code)
**Audiencia:** autor de claudio · experto en Go, Bubble Tea y Claude Code
**Destino:** repo interno
**Tipo:** propuesta
**Fecha:** 2026-11-30
**Versiones:** claudio rama `fix/resume-cwd-bucket` (commit `4518eb7`), Go 1.24.2, Claude Code 2.1.332
**Estado:** borrador; requiere cuatro decisiones (sección Pendientes)

## Resumen

El trabajo se organiza en tres olas y 23 PR. La ola 0 es serial y prepara el código para que los agentes no se pisen. La ola 1 son nueve paquetes nuevos sin interfaz, uno por agente, sin archivos compartidos. La ola 2 conecta cada paquete a la TUI en PR pequeños.

- Alcance: funciones 1 a 15 de `docs/PLAN-V2.md`, sin variables por proyecto y sesión (función 8) y sin backend tmux.
- Los conflictos se concentran en seis archivos. La ola 0 los resuelve con un registro de comandos, una interfaz de vistas y los tipos compartidos definidos por adelantado.
- Cada PR pasa las mismas cuatro compuertas automáticas en CI antes de la revisión.
- El límite real del paralelismo es la revisión humana de 23 PR, no la cantidad de agentes. Propuesta: no más de cuatro agentes a la vez.
- Duración estimada: 9 a 12 días de calendario con una persona revisando.

## Alcance

| # | Función | Paquete | Conexión |
|---|---|---|---|
| 1 | Estado por sesión | A | W1 |
| 2 | Notificaciones | B | W2 |
| 3 | Tokens del día | F | W4 |
| 4 | Remote Control | — | W9 |
| 5 | Tickets en el título | C | W3 |
| 6 | Título sincronizado | C | W3 |
| 7 | Color por grupo | H | W3 |
| 9 | Comandos guardados | H | W7 |
| 10 | Artefactos | D | W5 |
| 11 | Visor de conversación | E | W6 |
| 12 | Handoff | G | W8 |
| 13 | `claude` falso para pruebas | — | PR-01 |
| 14 | Limpieza de variables heredadas | — | PR-04 |
| 15 | Paquetes deb y rpm | I | W10 |

Los comandos guardados (función 9) pierden parte de su valor sin la función 8: se ejecutan en el directorio del proyecto con el entorno de claudio. El caso `aws sso login --profile $AWS_PROFILE` solo funciona si la variable ya existe en ese entorno.

## Conflictos

Archivos que varios agentes necesitarían editar a la vez, y cómo se evita:

| Archivo | Motivo | Solución |
|---|---|---|
| `internal/tui/sessions.go` | 3.718 líneas; toda vista y columna vive ahí | División por modo (PR-02) e interfaz `subView` (PR-03): una vista nueva es un archivo nuevo |
| `internal/tui/app.go` | `switch` de `execCommand` | Registro de comandos (PR-03): un comando nuevo es un archivo `cmd_<verbo>.go` |
| `internal/domain/session.go` | Campos nuevos en `SessionSummary` | Campos `Status`, `Tickets`, `CustomTitle` definidos en PR-03, antes de la ola 1 |
| `internal/claudefs/parser.go` | Cada función lee el JSONL a su manera | Lector único `transcript.Scan(path, visitor)` en PR-03 |
| `internal/metadata/store.go` | Comandos y color escriben `projects.toml` | Un solo dueño: el agente H |
| `CHANGELOG.md`, `README.md` | Todos los PR los tocan | Fragmentos `changes/<slug>.md`; se compilan al publicar la versión |

## Ola 0 — Base (serial)

Dos pistas después de PR-01: la pista TUI (PR-02, PR-03) y la pista de lanzamiento (PR-04) no comparten archivos.

| PR | Contenido | Depende | Validación |
|---|---|---|---|
| PR-00 | Cambios pendientes de la rama actual (`members`) | — | `go test ./...` |
| PR-01 | CI en GitHub Actions; `internal/testkit` con `claude` falso, `HOME` temporal y fixtures ficticios en `testdata/claude/`; pruebas golden de `ListSessions` y `ParseSummary`; método de prueba de binarios ya construido (sección "Prueba de binarios por PR") más rutas centralizadas en `internal/pathutil` | PR-00 | Las pruebas golden fallan al alterar un fixture; `make try` en nivel 1 no modifica ningún archivo del `HOME` real |
| PR-02 | División mecánica de `sessions.go` en un archivo por modo. Sin cambio de comportamiento | PR-01 | Golden sin cambios; capturas de la TUI idénticas antes y después |
| PR-03 | Registro de comandos, interfaz `subView`, tipos compartidos en `domain`, `transcript.Scan`, editor único de `~/.claude/settings.json` extraído de `statusline` | PR-02 | Los comandos existentes migrados al registro pasan las mismas pruebas |
| PR-04 | Subcomando `claudio run`; `launch.Options` (`SessionID`, `Name`, `RemoteControl`, `Settings`); limpieza de variables `CLAUDE_CODE_*` de sesión; sesiones nuevas con `--session-id` y `--name` | PR-01 | El `claude` falso registra argumentos y entorno; la prueba los compara |

Las capturas de la TUI usan `github.com/charmbracelet/x/exp/teatest`. El módulo existe (`go list -m`, 2026-11-30); su API no fue evaluada en este análisis.

## Ola 1 — Paquetes (paralela)

Cada agente trabaja en un worktree propio, crea un directorio nuevo y no edita nada fuera de él. Ningún paquete importa `internal/tui`. Todos dependen de PR-03; G depende también de PR-04.

| Agente | Paquete | Contenido | Pruebas |
|---|---|---|---|
| A | `internal/status` | Script de hooks, instalación y desinstalación con respaldo, lectura del archivo de estado, máquina de estados | Tabla de secuencias de eventos; el script recibe cargas JSON de `Notification` y se compara el archivo resultante |
| B | `internal/notify` | Envoltorio de `notify-send`; filtro de transiciones (solo espera y terminó, sin repetidos) | Ejecutor falso; tabla de transiciones |
| C | `internal/titles` | Análisis de `<TICKET>… <resumen>`; lectura y escritura de `tab-titles`; lectura y agregado de líneas `custom-title` y `agent-name` | Tabla de formatos; agregado idempotente; JSONL golden |
| D | `internal/artifacts` | Extracción de `Write`, `Edit`, `MultiEdit`, `NotebookEdit`; descarte de resultados con error; marca de archivo inexistente; apertura con la ruta como argumento, sin shell | Fixtures con cada herramienta; ruta con espacios y comillas |
| E | `internal/conversation` | Modelo de ítems (usuario, asistente, herramienta, razonamiento, aviso); búsqueda que excluye herramientas | Golden por fixture; búsqueda con y sin coincidencias |
| F | `internal/usage` | Tokens del día por `message.id`, con caché incremental por archivo | Fixture con un `message.id` repetido; cambio de día |
| G | `internal/handoff` | Pedido, extracción de la respuesta, separación de la línea `Title:`, archivo en `~/.claude/handoffs/`, ejecución con `claude -p --resume <id> --fork-session` | `claude` falso que responde con y sin línea `Title:`; error del proceso |
| H | `internal/metadata` | Comandos guardados (globales y por proyecto) y color por grupo en `projects.toml` | Ida y vuelta del archivo; un archivo v1 se lee sin pérdida |
| I | `packaging/` | Paquetes deb y rpm y flujo de publicación | Instalación del paquete en un contenedor y `claudio version` |

El agente F verifica además si `ParseSummary` cuenta dos veces los tokens de un `message.id` repetido: betools deduplica por ese campo y claudio no. Si se confirma, se corrige en un PR aparte.

Orden sugerido si se limita a cuatro agentes: primero A, C, D y H; después B, E, F y G. El agente I no bloquea a nadie y entra cuando haya lugar.

## Ola 2 — Conexión a la TUI

La pista 1 toca la tabla y el banner, que son compartidos: va en serie. La pista 2 solo agrega archivos y una línea de registro: va en paralelo.

**Pista 1:**

| PR | Contenido | Depende |
|---|---|---|
| W1 | Columna de estado; `claudio init` instala los hooks; `claudio hooks status` | A |
| W2 | Notificaciones al cambiar de estado; opción `[notify] enabled` | B, W1 |
| W3 | Tickets como etiquetas, `:title`, lectura de `custom-title`, color por grupo | C, H |
| W4 | Tokens del día en el banner | F |

**Pista 2:**

| PR | Contenido | Depende |
|---|---|---|
| W5 | Vista `:artifacts` | D |
| W6 | Vista `:view` con búsqueda mediante `/` | E |
| W7 | `:cmd` (lista, ejecución, edición) | H |
| W8 | `:handoff <foco>` | G, C, PR-04 |
| W9 | Opción `[claude] remote_control` | PR-04 |
| W10 | Publicación de la primera versión etiquetada | I |

## Compuertas

Automáticas, en CI, para todo PR:

```bash
go build ./...
go vet ./...
go test -race ./...
git diff --exit-code testdata/
```

Resultado esperado: los cuatro comandos terminan con código 0. El último falla si una prueba reescribió un archivo golden sin que el cambio esté en el PR.

Por tipo de PR:

- **Ola 0:** ningún cambio de comportamiento visible. Las capturas de la TUI son idénticas.
- **Ola 1:** el paquete no importa `internal/tui`; las pruebas no leen el `HOME` real; los fixtures usan datos ficticios, sin nombres de clientes.
- **Ola 2:** prueba de la vista con `teatest` y una verificación manual con `HOME` temporal y el `claude` falso, descrita en el PR con los pasos y el resultado observado.

Revisión: cada PR se abre como borrador, pasa una revisión de código automatizada y lo aprueba y fusiona una persona. Ningún agente fusiona.

## Prueba de binarios por PR

Las compuertas anteriores prueban paquetes. Esta sección cubre el binario compilado de cada PR, antes de fusionar y antes de publicar.

**Construido** (2026-11-30, sin commitear, verificado en este equipo): versión inyectada al compilar, `make try` en los tres niveles, `make smoke`, `claude` falso y plantilla de PR.
**Sin verificar:** el flujo `.github/workflows/ci.yml` y la descarga del artefacto con `gh run download`; no se ejecutaron porque todavía no existe un PR.
**Falta, en PR-01 y PR-04:** rutas centralizadas en `internal/pathutil` y la opción `claudio run --dry-run`.

### Riesgo que se controla

Un binario de PR ejecutado sobre los datos reales puede reescribir `~/.config/claudio/projects.toml`, instalar hooks en `~/.claude/settings.json`, agregar líneas a un transcript o mover sesiones. El directorio `~/.claude/projects` de este equipo pesa 284 MB (`du -sh`, 2026-11-30) y no tiene respaldo automático. La versión estable instalada tampoco se debe reemplazar por un binario sin fusionar.

### Binario identificable

- La versión deja de ser el literal `claudio 0.1.0` de `cmd/claudio/main.go` y se inyecta al compilar: `-ldflags "-X main.version=pr<N>-<sha>"`.
- CI compila el binario de cada PR para linux/amd64 y lo sube como artefacto de la ejecución.
- `claudio version` muestra versión, commit y si los datos son reales o de sandbox.

### Comando `make try`

Guarda el binario del PR en `~/.cache/claudio/pr/<N>/claudio`. Nunca escribe en `~/.local/bin/claudio`. No usa `XDG_DATA_HOME`: en este equipo esa variable apunta a `~/.config`, y el binario quedaría dentro del directorio que el nivel 2 copia y el nivel 3 respalda.

```bash
make try PR=12                # nivel 1, el predeterminado
make try PR=12 LEVEL=2
make try PR=12 LEVEL=3
make try PR=local             # el árbol de trabajo actual
scripts/try.sh 12 1 -- backend sessions   # con argumentos para claudio
```

Resultado esperado: imprime `try: version claudio pr12-<sha> (try level 1)`, el directorio de sandbox y abre la TUI. Al salir muestra las invocaciones que recibió el `claude` falso. Obtiene el binario con `gh run download` del artefacto de CI; si no existe, compila la cabeza del PR en un worktree temporal.

### Niveles de aislamiento

| Nivel | Datos | `claude` | Uso |
|---|---|---|---|
| 1 | `HOME` temporal con los fixtures de `testdata/claude/` | Falso | Todo PR |
| 2 | `HOME` temporal con una copia de `~/.claude/projects` y de `~/.config/claudio` | Falso | PR que cambian el parser, el agrupado o `projects.toml` |
| 3 | Reales | Real | PR que solo se validan contra el CLI real: PR-04, W1, W8, W9 |

En los niveles 1 y 2, `make try` fija `HOME`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME` y `XDG_DATA_HOME` a un directorio temporal, elimina `CLAUDIO_CONFIG`, `CLAUDIO_PROJECTS_ROOT`, `CLAUDIO_BACKLOG` y `CLAUDIO_TERMINAL` del entorno, y escribe un `config.toml` cuyo `[claude] bin` apunta al `claude` falso por ruta absoluta. claudio resuelve todas sus rutas con esas cuatro variables (`grep` sobre `internal/`, 2026-11-30), repartidas en seis paquetes; PR-01 las centraliza en `internal/pathutil` y agrega una prueba que falla si un paquete llama a `os.UserHomeDir` por fuera.

En el nivel 3, `make try`:

1. Copia `~/.claude/settings.json` y `~/.config/claudio/` a `~/.cache/claudio/try-backup/<fecha>/`.
2. Ejecuta el binario.
3. Al salir, muestra el `diff` de esos archivos contra el respaldo y el comando para restaurarlo.

El nivel 3 no respalda los transcripts. Un PR que escribe transcripts (W3, W8) se valida en nivel 3 solo sobre una sesión creada para la prueba.

### Smoke automático del binario

`scripts/smoke.sh <binario>` corre en CI sobre el artefacto y en local con `make smoke`, siempre en nivel 1:

```bash
make smoke
```

Resultado esperado: ocho líneas `ok` y `smoke: PASS`, con código 0. Verifica:

- `version` devuelve una versión inyectada; un binario sin versión falla.
- `init` escribe `config.toml` y conecta el status line dentro del sandbox.
- `statusline status` informa la instalación.
- `backend sessions` cuenta las tres sesiones de los fixtures.
- Un subcomando desconocido termina con código 2.
- La TUI arranca en un pseudoterminal, muestra el proyecto de los fixtures y termina con `:q` (`scripts/tui-drive.py`).
- Los archivos reales `settings.json`, `config.toml` y `projects.toml` tienen el mismo hash antes y después.

`claudio run --dry-run` se suma al smoke en PR-04. La navegación de la TUI se cubre en las pruebas de vista.

### Evidencia en el PR

Plantilla `.github/pull_request_template.md` con cuatro campos obligatorios: versión probada (`pr<N>-<sha>`), nivel, pasos ejecutados y resultado observado. Un PR con la plantilla vacía no se fusiona. Si se agregan commits después de la prueba, el `sha` deja de coincidir y la prueba se repite.

### Antes de publicar

1. Etiqueta `v2.0.0-rc.<n>` sobre `main`; CI genera binarios y paquetes.
2. Los paquetes deb y rpm se instalan en contenedores y corren `scripts/smoke.sh`.
3. El candidato se instala como binario diario durante el período que se defina, con la versión anterior conservada como `~/.local/bin/claudio.prev`.
4. Sin regresiones en ese período, la misma revisión se etiqueta `v2.0.0`. No se recompila.

Vuelta atrás: `mv ~/.local/bin/claudio.prev ~/.local/bin/claudio` y, si el candidato cambió el esquema de `projects.toml`, restauración del respaldo que `claudio` crea antes de migrar. Ese respaldo previo a la migración es requisito del agente H.

## Reglas para los agentes

- Una rama `feat/v2-<slug>` y un worktree por agente.
- Cada agente recibe la lista de rutas que puede editar. Si necesita cambiar un tipo compartido de PR-03, se detiene y lo informa; no lo cambia.
- Escritura sobre transcripts (agente C): se rechaza si la sesión está activa y queda pendiente hasta que termine.
- Ningún agente ejecuta el `claude` real ni lee `~/.claude` en las pruebas.

## Riesgos

1. **Revisión como cuello de botella.** 23 PR para una persona. Con más de cuatro agentes a la vez los PR esperan y las ramas se desactualizan.
2. **PR-03 define los contratos.** Un tipo mal diseñado obliga a rehacer paquetes de la ola 1. Mitigación: PR-03 incluye un comando y una vista de ejemplo migrados, y se revisa con más cuidado que el resto.
3. **Handoff con `--fork-session`.** La bifurcación deja una sesión nueva en el listado y falta medir su costo sobre una sesión larga. El agente G empieza por esa medición con el CLI real, fuera de las pruebas automáticas.
4. **Hooks globales.** Modifican `~/.claude/settings.json`; si el usuario administra ese archivo con un gestor de dotfiles, hay conflicto. El README actual ya lo advierte para el status line.

## Pendientes

- 🟡 **Alcance de los hooks:** globales por `claudio init` o por `--settings` solo en sesiones lanzadas desde claudio. El plan asume globales. Bloquea al agente A.
- 🟡 **Formato de `:view`:** texto plano con estilos propios o Markdown con `github.com/charmbracelet/glamour` (v1.0.1 existe; no evaluado). El plan asume texto plano en la primera versión. Bloquea W6.
- 🟡 **Período de uso del candidato** antes de etiquetar `v2.0.0`. Sin valor propuesto. Bloquea W10.
- 🟡 **Nivel intermedio con el CLI real y datos de sandbox.** El binario de Claude Code 2.1.332 contiene la variable `CLAUDE_CONFIG_DIR` (`strings`, 2026-11-30); su comportamiento no fue probado y claudio la ignora. Si funciona, permite validar PR-04, W1 y W8 sin tocar los datos reales. No bloquea: sin ella se usa el nivel 3.
- 🟡 **Herramienta de empaquetado:** `github.com/goreleaser/nfpm/v2` (v2.49.0 existe; no evaluado) u otra. Bloquea al agente I.
