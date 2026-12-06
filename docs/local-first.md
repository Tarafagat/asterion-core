# Asterion local-first

El tablero vive en el proyecto, no en Cloud:

- `.asterion/project.json`: etapas, fases, tareas, estados e IDs locales.
- `TASKS.md`: vista editable/importable por humanos y agentes.
- No requiere `asterion cloud login`; `asterion tasks local ...` funciona offline.

## Flujo

```bash
asterion tasks local init "Mi proyecto"
asterion tasks local add-stage "Etapa"
asterion tasks local add-phase <stage-id> "Fase"
asterion tasks local add-task <phase-id> "Tarea"
asterion tasks local board
asterion tasks local import AGENTS.md
asterion tasks local export --out TASKS.md
```

## CRUD local

`edit-stage`, `rm-stage`, `edit-phase`, `rm-phase`, `move-phase`, `edit-task`,
`rm-task`, `move-task`, `status` y `validate`.

## Filtros

`board --status`, `--stage` y `--query` filtran sin tocar Cloud.

## Cloud es opcional

```bash
asterion tasks local connect <proyecto-cloud>
asterion tasks local push
asterion tasks local pull
asterion tasks local disconnect
```

- `connect` solo guarda el slug; no sincroniza ni pide sesión.
- `push` es explícito: el local manda y crea/actualiza lo que falta en Cloud.
- `pull` es explícito: Cloud actualiza nombres, descripciones, IDs y estados de
  los items que ya existen; los items solo locales se conservan.
- `disconnect` borra el vínculo y los IDs Cloud, pero **nunca** borra el tablero
  local.
- La estrategia por defecto es manual: no hay sync automático ni telemetría.

## Reglas

- El local es la fuente de verdad para trabajar.
- Cloud es la capa extra de administración, equipo, permisos y auditoría.
- Un proyecto puede vivir para siempre sin Cloud.

## Plugin config y .env

Para un backend empaquetado como plugin, la configuración también puede viajar
por `.env`:

```bash
asterion plugin config export mi-backend --out .asterion/env --force
asterion plugin config import mi-backend --file .asterion/env
```

El import solo toma claves declaradas en `config_schema`, acepta claves planas
o `ASTERION_PLUGIN_CONFIG_*`, cifra los valores y nunca los imprime.
