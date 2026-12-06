# Asterion Core

**Open source, licencia Apache-2.0** (ver [LICENSE](LICENSE) y la sección
"Licencia" al final de este archivo). Asterion Core es todo lo que no
depende de facturarle a un cliente: el CLI, el Remote Agent, el sistema de
plugins, el motor de Provider Adapters (Go), y el dashboard local
(`backend-core` + `frontend-core`) con visualización de métricas y cálculo
de costo *estimado*. Self-hosted, sin límite artificial de servidores,
proyectos ni instancias. Asterion Cloud (repo `asterion-cloud`, licencia
AGPLv3) es el control plane administrado — el único lugar donde ese costo
estimado se convierte en una factura real, en fleet management, y en el
resto de los servicios pagos — Core nunca cobra ni factura a nadie, solo
estima y muestra.

## Filosofía V1: una sola plataforma, local-first

Asterion se construye como **una sola plataforma**: Core, CLI, agente, plugins y
Asterion Cloud comparten los mismos contratos. El proyecto y su tablero pueden
vivir en archivos `.asterion` y Markdown sin Cloud; conectar Cloud es una
decisión explícita del usuario. Los backends se empaquetan como plugins, se
identifican por instancia/puerto en el Service Registry y su configuración se
puede exportar/importar como `.env` cifrado, sin exponer secretos en logs.

### Estado de proveedores V1

- **GCP, OCI y Vercel:** probados y listos.
- **AWS y Azure:** contrato, capabilities e infraestructura de pruebas
  construidos; adapters todavía **no probados contra cuentas reales**. Se
  reportan como pendientes/simulados, nunca como recursos reales creados.
- **Hostinger y SSH fijo:** conector SSH con prueba real al guardar; no
  dependen de un adapter cloud.

Motor de aprovisionamiento multi-nube de Asterion, en Go. Un solo lugar
para la lógica de proveedores (AWS/Azure/GCP/OCI, y los que se agreguen
después), consumido tanto por el CLI como por la API de Asterion — nadie
más duplica esa integración:

```
        Asterion Core (Go)
         /              \
      CLI (Go)      API de Asterion (FastAPI/Python)
    cmd/asterion         vía app/services/core_client.py
         \              /
      Provider Adapters (internal/adapters)
     AWS · Azure · GCP · OCI · (el que sigue)
```

- El **CLI** habla con la **API de Asterion** para todo lo que es estado,
  permisos, sesión y auditoría (login, crear un proyecto, conectar una
  cuenta cloud, aplicar un plan). No le pega directo a un proveedor, y
  tampoco sabe nada de cómo la API arma o valida una sesión (Firebase u
  otra cosa) — eso es un detalle interno de la API. Así la API sigue siendo
  la que aplica RBAC y deja rastro en `audit_logs`.
- La **API de Asterion** le delega a **asterion-core** cualquier operación
  que implique hablarle de verdad a un proveedor — nunca reimplementa esa
  integración en Python.
- El **CLI** sí le habla directo a asterion-core para lecturas públicas que
  no dependen de un proyecto ni de sesión: `capabilities`, `providers`.

## Local-first, Cloud opcional

`asterion local` responde preguntas sobre la máquina donde corre el CLI
mismo — distinto de `instances` (un inventario de OTROS hosts) y de
`cloud` (vincularse con Asterion Cloud). Siempre devuelve **datos crudos,
nunca un costo**: cuánto sale ese consumo es un cálculo aparte que hace el
pricing engine del lado de Asterion Cloud, con la tarifa vigente del
proyecto, una vez que la instancia esté conectada. `asterion local` es la
capa de "analista de sistema" (qué es esta máquina, cuánto está usando);
la tarifa es una preocupación de otra capa, más adelante en la cadena.

```bash
asterion local info    # qué es: SO, arquitectura, CPU, RAM y disco totales, física/VM/contenedor
asterion local stats    # cuánto usa ahora: CPU%, RAM, disco, datos de red — sin costo
asterion local stats --watch --interval 5s   # repetir la medición
```

El CLI tiene dos modos sobre la misma idea de "instancia", pensados para
que un usuario pueda empezar completamente local y gratis, y recién
después decidir engancharse a Asterion Cloud sin recrear nada:

- **Local** (`asterion instances add/list/connect/remove`): un inventario
  de hosts SSH 100% en tu máquina (`~/.config/asterion/instances.json`).
  No requiere sesión ni toca la API de Asterion en absoluto.
- **Cloud** (`asterion cloud connect`, `asterion cloud install-agent`,
  `asterion cloud disconnect`): vincula una instancia local a un proyecto
  de Asterion Cloud. La identidad real del recurso es su id local
  (`inst_xxxxxxxx`, generado una sola vez al crearla) — se manda como
  `external_ref` al conectar, y si ese `external_ref` ya estaba conectado
  AL MISMO proyecto, la API **reusa la misma fila** en vez de crear una
  nueva; si ya está conectado a OTRO proyecto, lo rechaza (409) — hay que
  `cloud disconnect` primero (pide confirmar con un código de un solo uso
  por email, mismo mecanismo que `cloud login`). Local y Cloud son dos
  modos de administración sobre el mismo recurso, nunca dos instancias
  distintas. `--project <slug>` es opcional en `connect`/`install-agent`
  (obligatorio en `disconnect`, para saber de qué proyecto desvincularla):
  si se omite donde es opcional, se listan los proyectos de la cuenta
  logueada para elegir uno interactivamente, y si todavía no hay ninguno,
  el propio comando ofrece crear uno ahí mismo (nombre + descripción) en
  vez de mandar al usuario a buscar el slug a mano en el dashboard.

Una vez conectada, `asterion cloud install-agent` deja un servicio
(`systemd --user` en Linux) corriendo `asterion agent-run` en la máquina,
que reporta CPU/RAM/disco reales cada un minuto a la API — autenticado con
una API key propia de esa instancia, no con la sesión del usuario.

## Dashboard local: backend-core + frontend-core

`asterion local serve` es un tercer servicio, distinto del agente de arriba
y de asterion-core (el de los Provider Adapters): un dashboard web que
corre 100% en tu máquina para ver en el navegador lo mismo que
`asterion local info/stats` muestra en la terminal — más un costo estimado
calculado ahí mismo.

**El login ya no es con Google/Firebase.** Antes verificaba un ID token de
Google contra Firebase, lo que exigía tener un proyecto de Firebase real
solo para poder abrir un dashboard local. Ahora el acceso lo administra un
**token propio, generado por el CLI** (`internal/localauth`, Go) y guardado
en un YAML — cero dependencias externas:

```
   asterion local serve (CLI, Go)
          │
          ├─ ¿existe ~/.config/asterion/local-auth.yaml?
          │     no → genera un token, lo imprime UNA vez en la terminal,
          │          guarda solo su hash SHA-256 en el YAML (permisos 0600)
          │     sí → lo reusa (no puede volver a mostrarlo: solo tiene el hash)
          │
          ▼
   backend-core (FastAPI/Python)
          │
          ├─ POST /api/auth/token {token} → hashea, compara contra
          │  local-auth.yaml, si coincide arranca una sesión (cookie HttpOnly)
          ├─ métricas crudas (psutil)
          └─ costo estimado: shared/asterion_shared (misma fórmula que Cloud)
          │
          ▼
   frontend-core (React) — pantalla de login pide pegar el token
```

Puntos clave de diseño:

- **Dos servicios, dos puertos, dos propósitos.** El agente
  (`asterion agent-run`) empuja métricas a Asterion Cloud en segundo plano
  con la api-key de una instancia conectada. `backend-core` es un servidor
  HTTP con login humano (el token) que solo tú puedes abrir en el
  navegador — no hablan entre sí ni comparten sesión.
- **backend-core es Python/FastAPI**, no Go — deliberadamente, para poder
  reusar código de verdad con `backend/` (Asterion Cloud), que también es
  FastAPI. El cálculo de costo (`shared/asterion_shared/pricing.py`) es un
  único paquete Python instalado en modo editable por los dos: la fórmula
  nunca puede divergir entre Core y Cloud.
- **El token nunca se guarda en texto plano.** `local-auth.yaml` solo tiene
  el hash SHA-256 — el mismo patrón que ya usan las API keys de instancia.
  Si lo pierdes, no hay forma de recuperarlo: `asterion local auth rotate`
  genera uno nuevo (e invalida el anterior).
- **El archivo solo lo puede leer tu usuario del sistema operativo**
  (permisos `0600`) — la seguridad no depende de una cuenta externa, sino
  de quién tiene acceso al filesystem de esta máquina, que es exactamente
  el modelo de amenaza correcto para una herramienta que ya corre en
  localhost.
- **Precios: tabla pública + refresco en vivo.** backend-core trae una
  tabla de precios pública embebida (`backend-core/app/data/default_pricing.json`)
  para poder estimar costo sin conexión a nada. Si hay una sesión de
  `asterion cloud login`, la refresca periódicamente contra `GET /pricing`
  de Asterion Cloud (`PRICING_REFRESH_MINUTES`, default 60) y cachea el
  resultado en disco — funciona offline entre refrescos, y mejor con
  sesión.
- **Tab "Usuarios"**: crear/listar/quitar usuarios del sistema operativo
  de esta misma máquina desde el navegador, sin terminal — mismo motor y
  mismos 3 niveles que `asterion local user` (ver "Aprovisionamiento de
  usuarios de sistema" más abajo), vía un puente nuevo
  (`backend-core/app/osuser_bridge.py`) que le pide al binario `asterion`
  exactamente lo mismo que correrías a mano, con `--json`. Si la máquina
  no es Debian/Ubuntu o el proceso no corre como root, el tab explica el
  motivo exacto en vez de dejar que el primer intento falle sin contexto.

### Requisitos

Ya no hace falta nada externo: sin Firebase, sin cuenta de Google, sin
Asterion Cloud, sin MySQL, sin Redis. Solo:

1. **Python 3.10+** (para `backend-core/`).
2. **Node + pnpm** (para compilar `frontend-core/` una vez).

Con eso, `asterion local serve` funciona de punta a punta — ver el detalle
completo (variables de entorno, endpoints) en
[backend-core/README.md](backend-core/README.md) y
[frontend-core/README.md](frontend-core/README.md).

### Instalación (una vez)

`backend-core/venv` se crea solo la primera vez que corres `asterion local
serve` (crea el venv, instala `requirements.txt`) — no hace falta prepararlo
a mano. Si tu `python3` del PATH es muy nuevo para alguna dependencia
(pydantic-core/PyO3 suele ser la primera en fallar en versiones de Python
recién salidas), pasa `--python /ruta/a/otro/python3` con una versión más
estable. `frontend-core` sí hay que compilarlo aparte, una vez:

```bash
cd asterion-core/frontend-core
pnpm install
pnpm build
```

Config por entorno, en los dos: `.env.development`/`.env.production`
(cargados solos — `APP_ENV` en backend-core, el modo de Vite en
frontend-core — ver "Requisitos" arriba), `.env.example` como plantilla
para armar cualquiera de los dos desde cero.

### Uso

```bash
asterion local serve
# Token de acceso generado: 7f3a9c21...
# Guardado (hasheado) en ~/Library/Application Support/asterion/local-auth.yaml — no se vuelve a mostrar.
# Abrí http://127.0.0.1:8091 y pegá ese token.
```

(La ruta exacta depende del SO — `os.UserConfigDir()` de Go: `~/Library/Application
Support/asterion` en macOS, `~/.config/asterion` en Linux, `%AppData%\asterion` en
Windows. El mensaje siempre imprime la real, nunca una asumida — `backend-core`
la resuelve con el mismo criterio, ver `app/config.py`, para que ambos lados
miren siempre el mismo archivo.)

La primera vez imprime el token — cópialo, no queda en ningún otro lado en
texto plano. Las siguientes veces reusa el que ya existe (avisa que lo está
reusando, no lo vuelve a mostrar). Si lo perdiste:

```bash
asterion local auth rotate    # genera uno nuevo, invalida el anterior
asterion local auth status    # si hay uno configurado y desde cuándo (nunca el secreto)
```

Por default `local serve` bloquea la terminal (Ctrl-C para parar). Con
`--background` queda corriendo solo, desvinculado de la sesión (mismo
mecanismo que usan los plugins), y devuelve el control enseguida:

```bash
asterion local serve --background
# ✓ Dashboard local corriendo en segundo plano — http://127.0.0.1:60522 (pid 52021)
#   logs: .../asterion/logs/local-serve.log
#   detenerlo: asterion local stop (o el botón de apagar dentro del dashboard)

asterion local stop
```

También se puede apagar desde el propio dashboard — botón "Apagar
dashboard" junto a "Cerrar sesión", una vez logueado. Los tres caminos
(Ctrl-C en primer plano, `asterion local stop`, el botón del frontend)
terminan en lo mismo: `SIGTERM` al proceso, que uvicorn maneja de forma
prolija.

Si reconstruiste `frontend-core` (`pnpm build`) o `backend-core` cambió,
no hace falta el paso manual de parar y volver a levantar — `asterion
local restart` hace las dos cosas en un solo comando, reusando el mismo
puerto si estaba corriendo:

```bash
asterion local restart
# Deteniendo dashboard local (pid 52021, puerto 8091)...
# ✓ Dashboard local corriendo en segundo plano — http://127.0.0.1:8091 (pid 52099)
```

(El frontend en sí no necesita este restart: `backend-core` lo sirve en
vivo desde `frontend-core/dist` en cada request — un `pnpm build` nuevo
ya se ve al refrescar el navegador. `local restart` hace falta cuando
cambió código Python de `backend-core`, que sí vive cargado en memoria.)

## Estructura

```
asterion-core/
  cmd/
    asterion/         el CLI (`asterion ...`)
    asterion-core/    el servicio HTTP que sirve los Provider Adapters
  internal/
    capabilities/     qué operaciones puede declarar un proveedor
    adapters/         el contrato ProviderAdapter + Registry + un paquete por proveedor
    coreserver/       la API HTTP de asterion-core
    apiclient/        cliente Go de la API de Asterion (usa el CLI)
    coreclient/       cliente Go de asterion-core (usa el CLI, sin sesión)
    localstore/       inventario local de instancias (~/.config/asterion/instances.json)
    sysinfo/          datos crudos de la máquina (CPU/RAM/disco/red) — sin costo, usado por 'local' y 'agent-run'
    runtime/          Runtime Engine: Environment Discovery, config persistente, doctor, SSH/red/firewall, risk analysis
    safety/           Capability system (detect/inspect/plan/apply/verify/rollback) + firewall plan — solo lectura por ahora
    lab/              Asterion Lab: laboratorios de infraestructura en YAML, VMs QEMU reales (probado macOS/HVF y Linux/KVM) — ver README § Asterion Lab
    plugins/          plugins de terceros: manifiesto, instalación (git clone), proceso propio, config cifrada — ver README § Plugins
    upgrade/          'asterion upgrade': git pull en los repos hermanos del propio ecosistema (workspace de desarrollo) — nada que ver con internal/plugins, que administra plugins de terceros instalados
    localauth/        token de acceso a `local serve` (~/.config/asterion/local-auth.yaml) — reemplaza el login con Google
    cliconfig/        config y sesión persistidas en ~/.config/asterion/
  backend-core/       servicio local Python/FastAPI: login con token propio, métricas (psutil), costo estimado
  frontend-core/      dashboard React que consume a backend-core — build servido por él mismo
```

`shared/asterion_shared/` (fuera de `asterion-core/`, en la raíz del repo)
es el paquete Python con la fórmula de costo, compartido entre
`backend-core/` y `backend/` (Asterion Cloud) — ver
[`../shared/README.md`](../shared/README.md).

`go doc ./...` documenta cada paquete; los comentarios de paquete explican
el rol de cada uno con más detalle que este README.

## Compilar

Requiere Go 1.23+ (el `go.mod` fija el toolchain exacto vía `go 1.25.0`,
`go build`/`go run` lo resuelven solos si tienes `GOTOOLCHAIN=auto`, el
default).

```bash
cd asterion-core
go build -o asterion ./cmd/asterion
go build -o asterion-core ./cmd/asterion-core
```

Esta forma (`go build`/`go install` a secas) necesita que los repos
hermanos de la sección de abajo ya estén clonados al lado — `go.mod` los
referencia con `replace ../X`, así que si falta alguno ni siquiera
compila (`replacement directory ../asterion-lab does not exist`, visto
en vivo en una instancia recién clonada). `make build`/`make install`
(dos párrafos más abajo) no tienen ese problema: los clonan solos si
hace falta, antes de compilar.

Así compilado, `asterion --version`/`-v` muestra `dev` — no hay forma de
saber la versión real sin un paso explícito. `make build` compila el
mismo binario pero además le graba la versión del último commit (el
prefijo `VX.Y` que ya usan los mensajes de commit de este repo, ver
`Makefile`):

```bash
make build       # ./asterion --version -> vX.Y
make version      # solo el número, para scripts
```

Para instalar `asterion` de forma que puedas correrlo desde cualquier
lado sin pensar en `$PATH`, usa el Makefile en vez de `go install` a
secas:

```bash
make install
```

Deja el binario en **dos** lugares a la vez, con la versión ya grabada:
`$GOPATH/bin` (sin permisos especiales) y `/usr/local/bin` (con `sudo`
si hace falta — ya está en el `$PATH` de cualquier shell sin configurar
nada). Bug real que esto evita: si ya tenías un `asterion` viejo suelto
en `/usr/local/bin` (de una instalación manual anterior) y actualizás
solo con `go install`, ese viejo binario puede seguir ganándole en el
`$PATH` al nuevo — en silencio, sin ningún error, corriendo comandos
desactualizados. `make install` mantiene los dos lugares siempre
idénticos, así que no importa cuál resuelva primero tu terminal — y si
el `sudo` falla (por ejemplo corriendo esto sin una terminal
interactiva), te lo dice explícitamente en vez de fingir que quedó
listo. La alternativa manual, sin el `Makefile`, sigue siendo
`go install ./cmd/asterion` (deja `asterion --version` en `dev`, sin el
número de versión, y no toca `/usr/local/bin`).

Para compilar con todos sus módulos hacen falta, al lado de este repo, los
hermanos que declara como `replace ../X` en `go.mod` — `asterion-lab`,
`asterion-plugin-contract`, `asterion-language` — más `asterion-shared`
(dependencia editable de Python para `backend-core`, ver más abajo).
`make install`/`make build` (arriba) ya los clonan solos si falta alguno,
así que en general no hace falta nada más — pero con `asterion` ya
instalado, lo mismo está disponible sin pasar por `make`, para
resincronizar un workspace más tarde o para scriptearlo (`--json`):

```bash
asterion install prerequirements
# ✓ asterion-lab — clonado
# ✓ asterion-language — clonado
# ✓ asterion-plugin-contract — clonado
# ✓ asterion-shared — clonado
# ✓ 'asterion' recompilado con los módulos nuevos (...)
```

Correrlo de nuevo es seguro (repo ya clonado = se deja tal cual). Si clonó
algo nuevo, recompila `asterion` solo al final (`go install
./cmd/asterion` interno, sin `sudo` — si también usás `/usr/local/bin`,
`make install` después copia la versión ya recompilada ahí) — un binario
ya compilado no cambia porque aparezca código nuevo en disco, así que sin
este paso los comandos que dependían de lo recién clonado (`lab`/`vm`/
`container`/`images`/`language`, o `plugin` si lo que faltaba era
`asterion-plugin-contract`) seguirían sin funcionar hasta la próxima
recompilación manual.

De ahí en más, `asterion upgrade` mantiene ese workspace al día sin tener
que entrar a cada repo a mano:

```bash
asterion upgrade --list          # ver qué repos encontraría, sin tocar nada
asterion upgrade                 # git pull --ff-only en todos los que encuentre
asterion upgrade asterion-lab    # o solo uno puntual
```

Ninguno de los dos tiene que ver con los plugins de terceros instalados
(sección más abajo) — son exclusivamente el propio código fuente del
ecosistema.

## Levantar asterion-core

Dos formas equivalentes — misma lógica, mismo puerto default (`:8090`):

```bash
# Como subcomando del CLI (no hace falta compilar un binario aparte)
asterion core serve
ASTERION_CORE_ADDR=:9000 asterion core serve   # puerto custom por variable de entorno
asterion core serve --addr :9000               # o por flag

# Binario standalone — útil para, por ejemplo, una imagen de contenedor
# mínima con solo este servicio, sin el resto del CLI
./asterion-core
ASTERION_CORE_ADDR=:9000 ./asterion-core
```

Corre en primer plano (`Ctrl-C` para parar) — para dejarlo corriendo de
verdad, adminístralo con systemd/tu gestor de procesos igual que cualquier
otro servicio (no tiene su propio modo `--background` como `local serve`).

La API de Asterion (backend Python) apunta a esto con `CORE_SERVICE_URL`
en su `.env` (default `http://localhost:8090`). Si asterion-core no está
corriendo, el backend se degrada con gracia — el aprovisionamiento sigue
funcionando contra el estado propio de Asterion, solo que sin intentar la
llamada real al proveedor (ver `app/services/core_client.py`).

## URL pública para un servicio local: `asterion local tunnel`

Envuelve Cloudflare Tunnel (requiere `cloudflared` en el PATH — el comando
avisa cómo instalarlo si no lo encuentra) para exponer cualquier puerto
local con HTTPS real, sin depender de la IP pública ni de abrir un puerto
en el firewall/security group:

```bash
asterion local tunnel start                # expone el puerto de 'local serve' si está corriendo
asterion local tunnel start --port 8080    # o un puerto explícito, cualquier servicio
asterion local tunnel status
asterion local tunnel stop
```

Sin nada configurado usa un **quick tunnel** — Cloudflare genera una URL
`https://<random>.trycloudflare.com` al vuelo, sin cuenta ni dominio propio.
Probado en vivo: `asterion local tunnel start` contra el dashboard local
(`local serve`, puerto 8091) devolvió una URL real, respondida con `200`
por `curl` desde afuera — pública de verdad, no un simulacro.

Si ya tienes un dominio propio con un túnel con nombre creado a mano en el
dashboard de Cloudflare (Networks → Tunnels → tu túnel → "Install a
connector" te da un token), guárdalo una vez y `start` lo usa solo de ahí
en adelante:

```bash
asterion local tunnel config set --token <el-token-del-dashboard>
asterion local tunnel start   # ahora usa ese túnel con nombre, no un quick tunnel
asterion local tunnel config clear   # volver a modo quick tunnel
```

El token se cifra en disco (AES-256-GCM, misma implementación que ya usaba
`internal/plugins` para la config de un plugin — extraída a
`internal/secretbox` para poder reusarla acá sin duplicar el cifrado, con
su propia clave — nunca comparte ni pisa el `master.key` de los plugins).
`local tunnel config show` nunca vuelve a mostrar el valor guardado, solo
si hay uno.

## Modo local (sin sesión)

```bash
asterion instances add --name web-prod --host 10.0.0.5 --user ubuntu
asterion instances list
asterion instances connect web-prod   # abre una sesión SSH real
asterion instances remove web-prod
```

## Asterion Cloud

Login sin contraseña: se manda un código de un solo uso al email de tu
cuenta de Asterion (mismo mecanismo que ya usás para invitaciones de
proyecto). El CLI nunca ve cómo la API arma la sesión internamente — solo
recibe un access token + refresh token genéricos vía `/auth/cli/*`.

```bash
asterion cloud login --api-url https://api.tu-dominio.com --email tu-email@tuempresa.com
# Te pide el código de 6 dígitos que llegó por correo, y listo.

asterion whoami
asterion cloud logout
```

Vincular una instancia local a un proyecto (sin duplicarla):

```bash
asterion cloud connect web-prod --project 1
# ✓ Instancia local encontrada: web-prod
# ✓ Token de enrolamiento generado
# ✓ Instancia conectada a Asterion Cloud
```

Correrlo de nuevo sobre la misma instancia no crea una segunda fila:
reporta "ya estaba conectada" y reusa la existente.

Registrar la máquina donde corre el CLI como una instancia y dejar el
agente instalado y corriendo:

```bash
asterion cloud install-agent --project 1
```

El resto de la plataforma (cuentas cloud, motor de aprovisionamiento):

```bash
asterion projects list

# Conectar una cuenta cloud (las credenciales se cifran en el backend,
# nunca se guardan ni se muestran en texto plano de nuevo)
asterion cloud-accounts create \
  --project 1 --provider 2 --alias prod-aws --region us-east-1 \
  --cred access_key_id=AKIA... --cred secret_access_key=...

asterion cloud-accounts list --project 1

# Motor de aprovisionamiento: describir -> planificar -> confirmar -> aplicar
asterion provision describe --project 1 --type instance --spec '{
  "cloud_account_id": 1, "shape_id": 2, "image_id": 1,
  "region": "us-east-1", "instance_name": "api-prod", "storage_gb": 40
}'
asterion provision plan 5      # valida, arma el DAG de pasos, estima el costo mensual
asterion provision confirm 5   # aprobás explícitamente el plan estimado
asterion provision apply 5     # recién acá se ejecuta

asterion provision status 5
asterion instances list --project 1   # instancias del proyecto (no las locales)
```

Consultar qué sabe hacer cada proveedor:

```bash
asterion providers
asterion capabilities aws
asterion capabilities oci   # oci todavía no declara "pricing"
```

## Agregar un proveedor nuevo (DigitalOcean, Hetzner, Vultr, Alibaba, IBM...)

1. `internal/adapters/<proveedor>/adapter.go`: implementar `ProviderAdapter`
   (ver `internal/adapters/aws/adapter.go` como plantilla — `Code()`,
   `Capabilities()` con lo que declara soportar, los métodos `Create*` para
   aprovisionar recursos nuevos, y los `List*` para descubrir recursos que
   ya existen en la cuenta).
2. Registrarlo en `cmd/asterion-core/main.go`, agregándolo a
   `adapters.NewRegistry(...)`.
3. Nada más cambia: ni el CLI ni la API de Asterion necesitan tocarse — ya
   hablan con el `Registry` de forma genérica.

## Runtime Engine: `local status` / `local doctor` / `local config`

Distinto del Provisioning Engine (crea infraestructura en un proveedor):
el Runtime Engine (`internal/runtime/`) sabe leer y administrar **esta
máquina**, la que ya existe. Lo usan tanto `asterion local` como
`asterion agent-run` — un solo lugar para "qué hay instalado acá", nunca
duplicado entre el CLI y el agente.

```bash
asterion local status   # qué se detectó (systemd, firewall, reverse proxy, tunnel) + config vigente
asterion local doctor   # chequeo de salud: puerto escuchando, exposición, remote management
asterion local config show
asterion local config get service_port
asterion local config set service_port 9090
```

La detección es de solo lectura (nunca instala ni modifica nada todavía):
mira binarios en PATH y systemd, y para el puerto de la app hace una
conexión TCP real en vez de asumir — si no puede confirmar algo, devuelve
`"unknown"` o una lista vacía, nunca inventa un dato.

`backend-core` (el dashboard local, ver más abajo) no reimplementa nada de
esto: le pide exactamente los mismos comandos al binario `asterion` vía
subproceso (`app/runtime_bridge.py`) y muestra el mismo JSON — un único
Runtime Engine, dos formas de mirarlo (terminal o navegador).

### El Agent: heartbeat separado de las métricas

Además de las métricas cada 60s, `asterion agent-run` ahora manda un
**heartbeat** liviano cada 30s (`POST /agent/heartbeat`, configurable con
`--heartbeat-interval`) — así Asterion Cloud sabe "sigue vivo" sin
depender de que en ese ciclo haya habido métricas nuevas. Cloud calcula
`online`/`stale`/`offline` a partir de cuándo llegó el último heartbeat
(nunca lo guarda como un campo fijo, para que no quede pisado si el
proceso murió a mitad de camino) y lo expone en
`GET /instances/{id}/agent-status` — visible en el panel de cada instancia
en el dashboard de Cloud.

```bash
asterion agent status                      # estado LOCAL de ESTA máquina: clave guardada, systemd/launchd —
                                            # identifica sola la instancia (Host=localhost), sin pasarle nombre
asterion agent status <nombre-local>       # o el estado de cualquier otra instancia de tu inventario local
asterion cloud disconnect <nombre-local> --project <slug>       # desvincula del proyecto (pide código por email)
asterion cloud uninstall-agent <nombre-local> --project <slug>  # revoca en Cloud + desinstala el servicio local
```

**Identidad cloud, detectada una sola vez al arrancar.** Antes de entrar a
los dos loops de arriba, el agente prueba (`internal/cloudmeta`, ~800ms
de timeout por intento) los servicios de metadata de GCP/AWS/Azure/OCI —
si detecta uno, lo manda en cada heartbeat (`cloud_provider`/
`cloud_native_id`); si no detecta ninguno (server privado/bare-metal), no
manda nada nuevo y el agente sigue funcionando exactamente igual que
siempre. Con eso, si esa misma máquina ya estaba conectada por agente
ANTES de conectar la cuenta cloud a Asterion, el descubrimiento de
recursos por cuenta cloud la reconoce y ofrece **vincular en vez de
duplicar** — ver `asterion-cloud/README.md` § Motor de aprovisionamiento
multi-nube.

**El heartbeat ahora es de dos vías.** Su respuesta puede traer
`pending_jobs` — órdenes que Asterion Cloud dejó esperando para esta
instancia puntual (hoy, el único tipo es `os_user_manage`, ver
"Aprovisionamiento de usuarios de sistema" más arriba). El agente no
tiene ningún puerto propio abierto, así que nunca hay un canal nuevo que
abrir: se aprovecha el propio polling del heartbeat, que ya corre cada
30s. Cada job se ejecuta con el mismo motor (`internal/osuser`) que usa
`asterion local user` — nunca una reimplementación — y el resultado se
reporta a `POST /agent/jobs/{id}/result`. Un agente viejo que todavía no
sabe leer `pending_jobs` simplemente lo ignora (antes la respuesta era
`204` sin body; ahora es `200` con esa lista, vacía en el caso normal) —
100% retrocompatible. Que Cloud pueda de verdad despachar un job para una
instancia puntual depende de que el proyecto lo haya habilitado
explícitamente para ella (ver "rol del agente" en
`asterion-cloud/README.md`) — nada llega por default.

## Plugins de terceros

Cualquiera puede publicar en GitHub una integración para Asterion sin tocar
este repo. Un plugin es un **proceso separado**, con su propia API HTTP en
su propio puerto — nunca código que se carga adentro del proceso de
`asterion` (nada de `plugin.so`/cgo): así el plugin nunca tiene acceso a lo
que ya está en memoria del CLI (sesión, credenciales cloud descifradas), la
misma frontera de aislamiento que ya separa a dos programas cualquiera del
sistema operativo. La administración del ciclo de vida vive en
`internal/plugins/`; la definición del contrato en sí — qué es un
`plugin.yaml` válido — vive en el repo hermano
[`asterion-plugin-contract`](https://github.com/Tarafagat/asterion-plugin-contract)
(el **Asterion Plugin Contract**, APC), clonado al lado de este repo igual
que `asterion-lab` (`go.mod` lo referencia con `replace`). `internal/plugins.Manifest`
es un alias directo de `apc.Manifest` — hay una sola definición del
contrato en todo el ecosistema.

```bash
# ciclo de vida
asterion plugin install github.com/usuario/asterion-plugin-sii   # clona el repo, valida plugin.yaml
asterion plugin install ./mi-plugin-privado --link               # NO clona/copia nada — registra la carpeta tal cual
asterion plugin config set sii                                  # menú interactivo: elegís por número, secretos sin eco
asterion plugin config set sii rut_empresa=76.123.456-7 cert_password=...   # directo, para scripts/CI
asterion plugin services sii  # sus servicios externos (base, Redis): qué hay, qué falta — no toca nada
asterion plugin services up sii  # crea la base/usuario que falten en un motor ya existente y vuelca la conexión
asterion plugin start sii     # puerto libre elegido solo, espera el health check
asterion plugin list          # todos los instalados, con estado real (reconciliado contra el pid)
asterion plugin stop sii
asterion plugin remove sii    # para, borra el repo clonado y su config
asterion plugin update sii            # git pull --ff-only del repo clonado (--link se saltea siempre)
asterion plugin update --all          # ídem, para todos los instalados — uno que falla no corta el resto
asterion plugin connect sii --project mi-proyecto-a3f9c1   # lo vincula a un proyecto de Asterion Cloud
asterion plugin connect --all --project mi-proyecto-a3f9c1 # ídem, todos los instalados al mismo proyecto
asterion plugin disconnect sii        # lo desvincula (libre para reconectarlo a otro proyecto) — pide código por email

# crear un plugin nuevo
asterion plugin init mi-plugin --language go      # scaffold: ya cumple el contrato, compila tal cual
asterion plugin validate ./mi-plugin              # valida plugin.yaml + lo que referencia (openapi.yaml, schemas)
asterion plugin dev ./mi-plugin                   # arranca el plugin y confirma que su API real coincide con lo declarado
asterion plugin from-openapi mi-api.yaml          # infiere un plugin.yaml de partida a partir de una API REST propia
asterion plugin from-asterion mi-plugin.asterion --out ./mi-plugin   # compila un manifiesto declarado explícito en Asterion Language, y lo valida
```

`from-asterion` es la alternativa sin heurística a `from-openapi`: en vez de
inferir `resources`/`actions` adivinando por la forma de una URL (y a
veces adivinando mal — un endpoint de un segmento como `/enviar` sale
como "resource" en vez de "action"), el autor declara cada campo del
contrato explícito con llamadas `Contract.define(...)`,
`Contract.config(...)`, `Contract.resource(...)`, etc. en un `.asterion` — el
mismo lenguaje de `asterion language check`, pero un DSL separado (no
pasa por su analyzer de infraestructura). Ver
`asterion-language/spec/grammar.md` § "DSL de manifiesto de plugin" por la
gramática completa, y `asterion-language/examples/plugin-manifest.asterion`
por un ejemplo real y completo.

**Configurar un plugin con muchos campos, sin tipear cada clave.** Un
plugin real puede declarar 20+ campos de `config_schema` (JWT, dos bases
de datos, Redis, SMTP, CORS...). `asterion plugin config set <plugin>`
**sin** pares `clave=valor` abre un menú interactivo: lista los campos
numerados con su estado (`✓` ya configurado, `✗` obligatorio que falta,
`·` opcional), se elige uno por número, o `f` para completar de corrido
solo los obligatorios que faltan. Los campos marcados `secret` en el
`plugin.yaml` se piden **sin eco en la terminal** (vía `stty`; en
Windows, o si no está disponible, avisa que el valor se va a ver en vez
de fingir privacidad). Nada se guarda hasta confirmar con `g` — `q`
descarta.

Al guardar imprime el comando **no interactivo equivalente**, con los
secretos como `<clave>` en vez de su valor, para poder repetir la misma
config en otra máquina o dejarla documentada sin filtrar nada. La forma
con `clave=valor` no cambió en nada: sigue siendo la que usan scripts y
CI. Sin terminal interactiva (pipe, CI, cron) el menú no se abre — se
explica la forma manual y se sale, en vez de colgarse esperando una
línea que nunca llega.

### `asterion plugin services` — la infraestructura externa que un plugin necesita

Un plugin real no se configura solo con texto: necesita una base de datos
con su usuario y su clave, un Redis, cosas que alguien tiene que crear
antes. Los campos de `config_schema` son el resultado de ese trabajo, no
el trabajo. `plugin services` hace el trabajo y deja el resultado en la
config cifrada del plugin.

Lo que el plugin declara en su `plugin.yaml` (o con
`Contract.service(...)` en Asterion Language) es la necesidad: un
servicio, de qué tipo, qué base y qué usuario quiere, y a qué claves de
su propio `config_schema` volcar los datos de conexión (`maps_host`,
`maps_port`, `maps_user`, `maps_password`, `maps_database`, `maps_url`).

```bash
asterion plugin services fuelity_bot                    # DETECTA y reporta. No toca nada.
asterion plugin services up fuelity_bot                 # configura dentro de lo que YA existe
asterion plugin services up fuelity_bot --create        # además, levanta en contenedor lo que falte
asterion plugin services connect fuelity_bot db         # modo manual: apuntarlo a uno que ya exista
```

**El orden no cambia nunca**, y es lo central del diseño:

1. **Detectar.** ¿Hay ya un motor de ese tipo respondiendo? Si la config
   del plugin apunta a uno que funciona, no se toca nada.
2. **Configurar adentro de lo que existe.** Crea la base y el usuario que
   falten, con una contraseña generada con `crypto/rand`, y escribe
   host/puerto/usuario/contraseña en la config cifrada.
3. **Levantar un contenedor.** Solo con `--create`, nunca solo. Arrancar
   un servicio que nadie pidió —con un puerto y un volumen nuevos en la
   máquina de alguien— es justo la clase de sorpresa que este proyecto
   evita. Sin ese flag, un servicio sin motor se reporta con las dos
   salidas posibles y se sigue con los demás.

**Antes de guardar, se entra con la credencial.** Es el chequeo que hace
que lo guardado sirva de verdad: si el login falla, no se guarda nada. De
ahí sale la única negativa que sorprende al principio y tiene motivo: si
el usuario **ya existe** en el motor y no hay contraseña guardada para él,
el comando corta. No hay forma de averiguar la contraseña de un usuario
existente (ningún motor la devuelve), inventar una dejaría en la config
algo que no funciona, y rotarla en silencio dejaría afuera a cualquier
otra cosa que estuviera usando ese mismo usuario. Se resuelve eligiendo:
`--rotate-password` para asignarle una nueva, o `services connect` para
cargar la que ya tiene.

**`connect` es el modo manual.** Para una base administrada, un Redis
remoto, cualquier cosa que Asterion no puede (ni debe) crear: pide host,
puerto, usuario, contraseña y base —solo los que el manifiesto declaró
mapear—, valida la forma de cada uno (un puerto que no es un número, o
una URL pegada en el campo de host, se rechazan en el momento en vez de
guardarse para fallar mucho después), guarda y prueba la conexión. No
crea ni modifica nada del otro lado. No confundir con `asterion plugin
connect`, que vincula el plugin a un proyecto de Asterion Cloud.

Detalles que importan:

- **Se habla con cada motor por su CLI** (`psql`/`mysql`/`redis-cli`),
  mismo criterio que `asterion database backup` con `pg_dump`/`mysqldump`:
  cero dependencias Go nuevas. Si el cliente no está, se dice — no se
  finge un chequeo que no se hizo. Con una excepción útil: si el motor es
  un contenedor que Asterion levantó, se usa el cliente que ya viene
  adentro, así que `--create` funciona en una máquina sin `psql`
  instalado (lo normal en macOS).
- **Las credenciales de administrador viajan por entorno**
  (`PGPASSWORD`/`MYSQL_PWD`/`REDISCLI_AUTH`), nunca como argumento: un
  password en la línea de comandos queda en el historial y es visible en
  `ps aux` para cualquier usuario de la máquina. Se usan en el momento y
  no se guardan.
- **Idempotente.** Correrlo dos veces no cambia nada. Un contenedor que
  ya existía se arranca, no se recrea (recrearlo borraría los datos del
  plugin), y los tags de imagen son fijos, nunca `latest`.
- Los contenedores se llaman `asterion-<plugin>-<servicio>` y publican
  solo en `127.0.0.1`, con un volumen propio.

**Plugins privados sin repo, con `--link`**: `asterion plugin install <carpeta>
--link` registra esa carpeta tal cual está — nunca la clona ni la copia a
ningún lado, `Dir` en el registro apunta directo ahí. Pensado para
desarrollar (o simplemente probar) un plugin sin publicarlo, ni siquiera
en un repo git privado propio. Por seguridad, `asterion plugin remove` de
un plugin `--link` **nunca borra la carpeta** — solo lo desregistra (el
campo `linked` en el registro es justamente lo que se lo impide); es la
carpeta real del usuario, no una copia de la que Asterion sea dueña. El
dashboard tiene el mismo camino sin usar la terminal: tab "Plugins" →
"Desde carpeta local" → navegador de carpetas (marca con ✓ las que ya
tienen un `plugin.yaml` válido) → "Vincular esta carpeta".

Un repo de plugin es cualquier cosa con un `plugin.yaml` en la raíz —
ningún script de instalación arbitrario corre nunca, solo se lee este
manifiesto declarativo. Además de lo mínimo (`name`/`version`/`start`/
`port`/`health_path`/`config_schema`, sin cambios desde siempre), el APC
agrega campos opcionales para describir la API completa del plugin:

```yaml
name: sii
version: "1.0.0"
description: "Integración con el SII (Chile)"
contract_version: "asterion.plugin/v1"
start:
  command: python3
  args: ["-m", "app.main"]
port: 0              # 0 = Asterion elige un puerto libre
health_path: "/health"
config_schema:
  - key: rut_empresa
    label: "RUT de la empresa"
    type: string
    required: true
  - key: cert_password
    label: "Clave del certificado"
    type: string
    secret: true
    required: true
permissions:
  network: ["sii.cl"]
  secrets: true
services:                       # infraestructura externa — ver 'plugin services'
  - name: db
    kind: postgres              # postgres | mysql | mariadb | redis
    version: "16"
    database: sii
    user: sii_app
    maps_host: db_host          # a qué claves del config_schema de arriba
    maps_port: db_port          # volcar la conexión, una vez resuelta
    maps_user: db_user
    maps_password: db_password
    maps_database: db_name
resources:
  - name: invoices
    endpoint: /invoices
    crud: [create, read, list]
actions:
  - name: issue_invoice
    method: POST
    endpoint: /invoices/{id}/issue
```

Ver la especificación completa, con todos los campos y un plugin de
referencia funcionando (`dummy-fs-provider`), en
[`asterion-plugin-contract/spec/apc-v1.md`](https://github.com/Tarafagat/asterion-plugin-contract/blob/main/spec/apc-v1.md).

`frontend-core` renderiza el formulario de configuración de cada plugin
directamente a partir de `config_schema` — un plugin nuevo no requiere ni
una línea de UI en Asterion Core, y `backend-core` expone un reverse proxy
(`/api/plugins/<nombre>/proxy/*`) hacia la API del plugin para que el
navegador nunca tenga que saber en qué puerto quedó corriendo.

**El dashboard también deja *usar* el plugin, no solo instalarlo/arrancarlo.**
La lista de plugins (tab "Plugins") muestra tarjetas chicas — nombre, versión,
estado, la dirección real `127.0.0.1:<puerto>` donde está corriendo su API, y
tres botones: Abrir panel / Arrancar-Detener / Desinstalar. Apretar "Abrir
panel" entra a una vista dedicada de ese plugin con:

- **El dashboard propio del plugin, embebido de verdad.** Un `<iframe>`
  apuntando a `/api/plugins/<nombre>/proxy/` — el mismo reverse proxy que ya
  existía, sirviendo esta vez el frontend completo del plugin (no solo
  llamadas a su API). Si el plugin no trae ningún frontend propio (una API
  puramente REST), el Asterion Plugin Contract genera uno solo con lo que el
  `plugin.yaml` declara — ver `pdk.MountFrontend` en `asterion-plugin-contract`
  — así ningún plugin queda "sin cara" solo por no tener un React hecho a
  mano.
- **Características**: tabla con descripción, autor, licencia, permisos
  declarados, y la dirección de la API, leído directo del manifiesto.
- **Configuración**: el formulario que antes vivía en la tarjeta de la
  lista — un campo por entrada de `config_schema`, auto-generado.
- **Endpoints**: tabla de solo lectura (método, ruta, qué es/estructura) de
  cada `resource`/`action` declarado — catálogo de referencia, no un tester
  interactivo (ese trabajo lo hace el panel embebido del propio plugin,
  arriba).
- **Asterion Cloud**: el form de `connect`, si el plugin todavía no está
  vinculado a un proyecto.

Todo esto sale del manifiesto sin que `frontend-core` tenga código
específico de ningún plugin puntual — un plugin de terceros que declare
`resources`/`actions` nuevos aparece con su fila en la tabla de Endpoints
sin tocar una línea de este repo.

Puntos clave de diseño:

- **Config cifrada, nunca en el cliente.** Cada valor se cifra con
  AES-256-GCM antes de tocar disco (`~/.config/asterion/plugins/config/`,
  clave propia generada la primera vez en `master.key`, igual que
  `local-auth.yaml`). Al arrancar el proceso, la config descifrada se le
  pasa por variables de entorno (`ASTERION_PLUGIN_CONFIG_*`) — nunca queda
  en un archivo que el propio plugin tenga que leer y loguear por error.
  Los campos marcados `secret` en el manifiesto nunca se vuelven a mostrar
  en texto plano, ni siquiera al dueño de la máquina.
- **Plugins privados, gratis por construcción.** `asterion plugin install`
  hace `git clone` — si tu git ya tiene credenciales para un repo privado
  (agente SSH, credential helper), la instalación funciona igual que con
  uno público. No hace falta (ni existe) un mecanismo de auth aparte para
  "plugins privados".
- **Identificador único para Cloud.** Al instalarse, cada plugin recibe un
  `external_ref` (`plg_` + 128 bits de `crypto/rand`) generado una sola vez
  en esta máquina — la misma idea que `inst_xxxxxxxx` para instancias (ver
  más arriba). `asterion plugin connect` lo manda a
  `POST /projects/{project_slug}/plugins/connect-local`: si ese mismo
  plugin se reconecta AL MISMO proyecto, Cloud reusa la fila existente en
  vez de duplicarla; si ya está conectado a OTRO proyecto, lo rechaza
  (409) — hay que `asterion plugin disconnect` primero (pide confirmar
  con un código de un solo uso por email, mismo mecanismo que
  `cloud login`), y recién ahí queda libre para conectarse a cualquier
  proyecto, el mismo de antes o uno distinto. Cloud nunca ve el proceso
  del plugin ni su configuración — solo que existe, su nombre/versión, y
  a qué proyecto pertenece.
- **La instalación entera es portable.** Todo lo de este sistema vive bajo
  `~/.config/asterion/plugins/` (repos clonados, estado, config cifrada,
  la master key) — clonar `~/.config/asterion/` completo a otra máquina
  alcanza para reproducir los plugins instalados ahí, sin un mecanismo de
  export/import aparte.

**Estado real, sin adornos**: el arranque/parada de procesos y la
detección de si siguen vivos usan señal 0 (POSIX) — confirmado en
Linux/macOS; en Windows `asterion plugin status` no puede confirmar el
estado del proceso y lo dice explícitamente en vez de inventarlo (mismo
criterio que `sysinfo`/`safety` en el resto de este README), y el proceso
del plugin queda ligado a la consola porque Windows no tiene `Setsid`. El
APC agrega `permissions` (qué red/filesystem/base de datos/secretos declara
necesitar un plugin) y `contract_version` (Asterion rechaza un manifiesto
que declare una versión de contrato que no reconoce), probado en vivo con
`asterion plugin validate` sobre manifiestos rotos a propósito — pero
`permissions` sigue siendo **declarativo, no forzado**: instalar un plugin
de un tercero sigue siendo, hoy, ejecutar su proceso con los mismos
privilegios que tu usuario del sistema operativo. Forzarlo de verdad
requeriría correr el plugin dentro de un contenedor/VM de Asterion Lab en
vez de como proceso directo — no está hecho todavía. Tampoco hay un índice
curado de plugins más allá del `plugin_catalog` de Asterion Cloud (la
marketplace pública, ver su README) — la mitigación actual sigue siendo el
manifiesto declarativo (nunca se corre nada que no esté ahí) más que el
usuario elige explícitamente qué instalar.

### Ciclo de desarrollo de un plugin: `restart`, `logs`, `build`

```bash
asterion plugin build mi-plugin            # compila el backend (go build / venv+pip) y, si tiene, el frontend (pnpm)
asterion plugin start mi-plugin --build    # o: compilar justo antes de arrancar, en un solo paso
asterion plugin restart mi-plugin          # reinicia el binario/dist YA COMPILADOS, recupera el mismo puerto
asterion plugin restart mi-plugin --build  # editar código → build → restart, en un solo comando
asterion plugin logs mi-plugin             # últimas 50 líneas de stdout+stderr del proceso
asterion plugin logs mi-plugin --follow    # -f, como 'tail -f' — Ctrl+C para salir
```

`plugin build` es un paso explícito a propósito — Asterion nunca ejecuta
código de un plugin de terceros por su cuenta, ni siquiera para
compilarlo. Sabe preparar dos lenguajes hoy: `language.name="go"` (`go
build`, asegurándose antes de que
`~/.config/asterion/plugins/repos/asterion-plugin-contract` esté clonada
— todo plugin en Go la referencia con `replace` en su propio `go.mod`) y
`"python"` (crea/sincroniza el virtualenv con `pip install -r
requirements.txt`; `Contract.language(..., venv=..., requirements=...)`
en Asterion Language deja declarar explícitamente dónde viven ambos si
el plugin no sigue la convención de `start.command`). Si además el
plugin tiene un frontend propio (`frontend/package.json`), el mismo
comando corre `pnpm install && pnpm build` ahí, sea cual sea el lenguaje
del backend.

`plugin restart` no es lo mismo que encadenar `stop` + `start` a mano:
espera a que el proceso viejo termine de verdad antes de arrancar el
nuevo, así el plugin recupera el mismo puerto que tenía (si nada más lo
tomó mientras estaba parado). Sin `--build` (default) reinicia el
binario/dist que ya estaban compilados — si editaste código desde el
último `plugin build`, esos cambios no se propagan solos.

`plugin logs` lee el mismo archivo al que `start`/`restart` ya redirige
stdout+stderr — no hace falta que el plugin haga nada especial para que
funcione, pero tampoco muestra más de lo que el plugin ya loguea por su
cuenta.

### `asterion doctor` — diagnóstico de un plugin (salud, entorno, seguridad, deployment)

```bash
asterion doctor               # Environment/AI/Deployment de esta máquina + una línea por plugin instalado
asterion doctor fuelity_bot    # reporte completo de ESE plugin
asterion doctor fuelity_bot --json
```

No es lo mismo que `asterion local doctor` (ver § Runtime Engine más
arriba): ese mira ESTA MÁQUINA como host (puerto expuesto, systemd,
reverse proxy). Este mira un PLUGIN: su proceso, los servicios externos
que declara (reusando `plugin services` por dentro), y si su lenguaje
coincide con lo que hay instalado acá.

Secciones, y qué significa cada una de verdad:

- **Health.** El proceso está corriendo (reconciliado contra el pid real,
  mismo chequeo que `plugin status`) y, si declara `health_path`, un GET
  real contra él — no "el proceso existe", sino "contestó 200". Por cada
  servicio declarado (`Contract.service(...)`), el mismo `pluginsvc.Detect`
  que usa `plugin services`, y si ya está listo, la versión real del motor
  (`SHOW server_version`/`SELECT VERSION()`/`INFO server`, con la
  credencial YA resuelta del plugin — nunca una de administrador).
- **Environment.** El `language.version` declarado contra lo que esta
  máquina realmente tiene instalado (`go version`/`python3 --version`) —
  un desajuste de versión mayor es la causa más común de "en mi máquina
  compilaba".
- **Security.** Dos clases de hallazgo que nunca se confunden en el texto:
  lo que Asterion mismo **fuerza** (un contenedor que levantó él nunca es
  `--privileged` y publica solo en `127.0.0.1` — verificado en vivo contra
  `docker inspect`, no asumido) se dice con un "✓" tranquilo; lo que el
  `plugin.yaml` **declara** (`permissions.filesystem`/`permissions.network`)
  siempre se rotula "declarado" — nada en Asterion sandboxea el proceso de
  un plugin a nivel de SO, así que mostrarlo como "✓ restringido" sería
  prometer una garantía que no existe. Además: un `.env` (o variante)
  **trackeado por git** en el repo del plugin es un `fail` con el comando
  exacto para sacarlo (`git rm --cached`) — el riesgo real y nombrable es
  que ya viajó al historial, no que exista en el disco.
- **Networking.** Los hosts declarados en `permissions.network`, con el
  mismo cuidado de lenguaje: "declarado solo hacia: x, y", nunca "tráfico
  restringido a x, y".
- **AI.** Si hay un `claude` en el PATH (o una carpeta `.claude/`), cuántos
  servidores MCP hay declarados en un `.mcp.json`/`.cursor/mcp.json`
  /`.vscode/mcp.json` del directorio actual, y si hay algún `.asterion` ahí
  con `AGCA.*`/`Tool.*` (ver `asterion graph`) — "disabled" si no hay
  ninguno, no es un interruptor global, es por archivo.
- **Deployment.** `Local` (siempre), `Docker` (mismo diagnóstico que
  `plugin services` — distingue "no instalado" de "instalado pero el
  daemon no responde"), y por cada proveedor de nube (AWS/GCP/OCI/
  Azure/Vercel) si hay credenciales donde ESE proveedor las busca (la
  variable de entorno o el archivo que su propio CLI dejaría tras un
  login) — nunca si el despliegue en sí va a funcionar, eso solo se sabe
  al intentarlo.

### `asterion import` — convertir un proyecto que no sabe nada de Asterion

La puerta de entrada para adoptar Asterion sin reescribir nada: en vez de
"migrá tu infraestructura", el camino es "ejecuta esto y mira qué detectó".

```bash
asterion import .                                   # escribe ./app.asterion
asterion plugin from-asterion app.asterion --out .  # lo compila a un plugin.yaml real
asterion plugin validate .                          # confirma que cumple el contrato
asterion plugin install . --link                    # probarlo local
```

Lee lo que el proyecto YA tiene — nunca reescribe nada de él — y entrega
un `.asterion` (la misma fuente editable de siempre, nunca un
`plugin.yaml` generado a mano) con lo que pudo inferir:

| De dónde sale | Qué infiere |
|---|---|
| `go.mod` / `requirements.txt`, `pyproject.toml` / `package.json` / `Cargo.toml` | lenguaje (y versión, si está declarada) |
| `Dockerfile` (`CMD`/`ENTRYPOINT`, `EXPOSE`) | comando de arranque y puerto — la señal de más confianza, es lo que YA usa para correr en producción |
| `Procfile` (`web: ...`) | comando de arranque, si no hay Dockerfile |
| `package.json` (`scripts.start`) | comando de arranque, como último recurso antes de una convención |
| `.env.example`/`.env.sample`/`.env.template` | cada variable como `Contract.config(...)` — `type="secret"` por el NOMBRE (`PASSWORD`, `TOKEN`, `API_KEY`...), `required` según si el ejemplo la deja vacía |
| `docker-compose.yml` | la imagen de cada servicio (`postgres:16`, `redis:7`...) como `Contract.service(...)` |
| `prisma/schema.prisma` | el `datasource` (`provider`+`url = env("...")`) como otro `Contract.service(...)` |
| `requirements.txt`/`package.json` (psycopg2, pymysql, ioredis...) | señal débil, solo para desempatar el motor de un `DATABASE_URL` genérico que no trae esquema |

Nada se completa adivinando en silencio: cada línea generada lleva un
comentario que dice si salió de una fuente directa ("detectado en
Dockerfile") o es una convención razonable ("adivinado: convención de
`go build`"), y lo que no se pudo inferir en absoluto queda como un
placeholder con `⚠` — nunca un dato inventado que parezca confiable. Para
instalarlo en otra máquina (o compartirlo), esa carpeta se sube a un repo
git propio — un plugin de Asterion ES cualquier repo con un `plugin.yaml`
válido en la raíz, no hace falta ningún paso de "publicar" especial.

### `asterion mcp` — Asterion como servidor MCP para cualquier agente de código

No compite con Claude Code, Cursor, Copilot o Gemini CLI — es para que
cualquiera de ellos le pida infraestructura real a Asterion sin saber
hablar con Docker, `psql` o un SDK de nube, y sin que el agente necesite
acceso de root a la máquina.

```bash
asterion mcp init    # declara el servidor en .mcp.json de este proyecto + escribe ASTERION.md
asterion mcp serve   # lo que .mcp.json invoca — JSON-RPC 2.0 por stdin/stdout, no es para correr a mano
```

`mcp init` es no destructivo: si `.mcp.json` ya existe, le agrega la
entrada `"asterion"` sin tocar el resto; si `CLAUDE.md` existe en el
directorio, le suma una línea apuntando a `ASTERION.md` (una sola vez,
nunca duplicada); `ASTERION.md` no lo crea si ya existe, salvo `--force`.

Siete herramientas, todas backed por código real (nada queda como un
stub que promete algo que no hace):

- **inspect_project** — de solo lectura. Si el directorio ya es un plugin
  (`plugin.yaml`), devuelve lo que declara y, si está instalado, el mismo
  diagnóstico que `asterion doctor`. Si no, el mismo escaneo que
  `asterion import` (sin escribir nada).
- **run_service** — ¿ya hay un motor alcanzable ahora mismo? Solo detecta.
- **create_environment** — asegura un motor USABLE: reusa uno que ya
  responda, o si no hay ninguno (o el que hay no se puede usar — pide una
  contraseña que no se tiene, por ejemplo), levanta uno propio en un
  contenedor, en un puerto libre. Devuelve host/puerto/usuario/contraseña
  de un usuario de aplicación recién creado — nunca de administrador, y
  nunca una forma de llegar a un shell del host. Llamar a esta tool POR SU
  NOMBRE es, en sí, el pedido explícito que el resto de este proyecto
  exige antes de crear infraestructura — no hace falta (ni existe) un
  flag `--create` acá.
- **request_capability** — un único punto de entrada a `run_service`/
  `create_environment`/`read_logs`/`run_tests`/`deploy_preview` por nombre
  de capability, para quien prefiere no acordarse de 7 nombres de tool. No
  agrega una capa de permisos propia: dispara la misma función que la tool
  dedicada.
- **read_logs** — la cola del log de un plugin instalado.
- **run_tests** — el test runner CONVENCIONAL del lenguaje declarado
  (`go test ./...`, `pytest`) adentro de la carpeta del plugin — nunca un
  comando arbitrario que el agente pase como texto.
- **deploy_preview** — compila y arranca un plugin para probarlo. Hoy solo
  `target="local"`; cualquier otro destino se rechaza explícito en vez de
  fingir un despliegue que no está cableado (mismo criterio que los
  adapters `aws`/`azure` de este repo).

### `asterion plugin export` — empaquetar un plugin fuera de Asterion

```bash
asterion plugin export mi-plugin --out ./mi-plugin-export
```

Compila el plugin (mismo `Build()` que `plugin build`) y arma una
carpeta autocontenida, corrible **sin el CLI de Asterion ni su máquina
de estado**:

- **`.env_asterion_produced`** — exactamente las mismas env vars que ya
  arma `asterion plugin start` (`ASTERION_PLUGIN_NAME`/`PORT`/`DIR`/
  `CONFIG_*`), con los valores REALES ya configurados vía `plugin config
  set`. Contiene secretos de verdad — permisos `0600`, excluido en el
  `.gitignore` que el propio export genera, **nunca se commitea**.
- **`frontend/.env.production`** (solo si el plugin tiene frontend
  propio) — únicamente los campos de `config_schema` marcados
  explícitamente no-secretos. El build del frontend nunca ve
  `.env_asterion_produced`: cualquier variable que un bundler exponga
  termina siendo pública en el bundle que descarga el navegador.
- **`Dockerfile`** de referencia (multi-stage, según `language.name` —
  Go o Python, más un stage de Node si hay frontend) — un punto de
  partida para `docker build` que **tú** corres; Asterion nunca ejecuta
  Docker por su cuenta. Confirmado en vivo: si el código del plugin
  escucha en `127.0.0.1` (la convención de desarrollo local), `docker
  run -p` no le va a llegar — tiene que escuchar en `0.0.0.0` para
  responder a través de un puerto publicado de Docker.
- **`README_ASTERION_EXPORT.md`** — cómo correrlo, con y sin Docker, sin
  asumir que quien lo lee tiene el CLI de Asterion instalado.

Un plugin Python no lleva su venv copiado (no son portables entre
máquinas — referencian rutas absolutas del intérprete original); el
README generado explica cómo recrearlo, o usar el `Dockerfile`, que
instala las dependencias desde cero. `--include auto|backend|both`
controla si se empaqueta el frontend (default: `auto`, según si el
plugin tiene `frontend/package.json`); `--port` fija el
`ASTERION_PLUGIN_PORT` del `.env` exportado (default `8080` — el puerto
de desarrollo actual no existe fuera de esta máquina).

### `asterion plugin system` — varios plugins interconectados desde un `.asterion`

Un sistema de plugins es un archivo `.asterion` que usa el DSL
`System.*` (ver
[`asterion-language/spec/grammar.md`](https://github.com/Tarafagat/asterion-language/blob/main/spec/grammar.md)
§ "DSL de sistema de plugins" y su
[TUTORIAL.md](https://github.com/Tarafagat/asterion-language/blob/main/docs/TUTORIAL.md)
§ 7) para declarar varios plugins ya instalables y cómo se conectan
entre sí, en vez de instalar/configurar/arrancar/conectar cada uno a
mano:

```python
# sistema.asterion
db  = System.plugin(route="./mi-plugin-db", principal=true)
api = System.plugin(route="./mi-plugin-api", requires=["node@20.11.0"])

System.wire(to=api, key="DATABASE_URL", from=db)
System.wire(to=api, key="DB_NAME", from=db, field="env:database_name")
```

```bash
asterion plugin system apply sistema.asterion --build     # instala, compila, arranca y conecta todo
asterion plugin system watch-install sistema.asterion     # servicio de fondo: reaplica solo si un puerto cambia
asterion plugin system watch-uninstall sistema.asterion   # lo quita
asterion plugin system export sistema.asterion --out ./salida   # cada plugin a su carpeta portable + un .env combinado
```

`system apply` instala cada plugin declarado (carpeta local con `route`
relativo, o clona si es una URL de git — `--link` implícito para rutas
locales), marca el que declaró `principal=true` (mismo campo `IsMain`
que ya usa `asterion local tunnel start`), resuelve cada `System.wire`
contra el estado REAL del plugin origen (su puerto real en runtime, o
una config ya guardada con `field="env:<clave>"`) y arranca todo en el
orden del archivo — el propio lenguaje no permite referencias hacia
adelante, así que ese orden ya es el de instalación/arranque correcto.
El `.asterion` nunca puede contener un secreto real: `System.wire` solo
declara qué clave copiar de dónde, nunca un valor — los secretos de cada
plugin se siguen configurando aparte con `plugin config set` de siempre.
Correrlo de nuevo es seguro e idempotente (no reinstala lo que ya está,
no reinicia lo que no cambió de wiring).

`requires=[...]` en `System.plugin(...)` le pide a Asterion toolchains
para ese plugin antes de compilarlo — tres niveles, honestos sobre lo
que hace cada uno:

| Forma | Qué pasa |
|---|---|
| `"node@<versión exacta>"` (ej. `"node@20.11.0"`) | Se descarga sandboxed desde nodejs.org, se verifica contra `SHASUMS256.txt`, se cachea en `~/.config/asterion/plugins/toolchains/` — nunca toca un Node ya instalado en el sistema. pnpm viene con Node vía Corepack, no se declara aparte. |
| `"python"` / `"go"` (sin versión, a propósito) | Solo se VERIFICA que ya estén en el PATH — ninguno de los dos publica un tarball portable oficial tan limpio como el de Node como para descargarlo sandboxed. |
| `"java"` / `"c"` / `"gcc"` / `"clang"` | Error explícito con el motivo (sin vendor de JDK obvio; un compilador de C depende de headers/libs del sistema) — nunca un intento silencioso que falle después de forma confusa. |

`watch-install` instala un servicio de fondo — systemd `--user` en
Linux, `LaunchAgent` en macOS, Scheduled Task en Windows, mismo
mecanismo que ya usa `asterion cloud install-agent`, pero un servicio
HERMANO e independiente, sin depender de una sesión de Cloud — que
reaplica el archivo cada `--interval` (default 20s). Si el puerto de
algún plugin cambia (ej. un restart que no pudo recuperar el último
puerto), el próximo tick lo detecta y reconecta/reinicia lo que
dependía de él, sin que nadie tenga que correr `apply` a mano. Es
sondeo, no push instantáneo.

`system export` es el mismo `plugin export` de arriba, corrido una vez
por plugin del sistema, cada uno en su propia subcarpeta — más un
`.env_asterion_produced` combinado a nivel sistema (variables de todos
los plugins, prefijadas por su nombre de variable del `.asterion` en
mayúsculas, ej. `DB__ASTERION_PLUGIN_PORT`) como referencia única para
editar todo desde un solo lugar. Los `System.wire` con `field="port"` se
resuelven contra puertos FIJOS asignados en el momento del export (8080,
8081, ... en el orden del archivo), no contra el puerto efímero de
desarrollo — bajo el supuesto de que los servicios se despliegan juntos
en el mismo host; si el destino real es otro, hay que editar a mano los
`.env_asterion_produced` de cada subcarpeta.

## Infrastructure Safety Lab

La pregunta que motiva todo este sistema: *"si instalo ufw en una instancia
y me bloqueo el SSH a mí mismo, ¿cómo recupero el acceso?"* — la respuesta
de Asterion hoy es que **no puede pasar desde Asterion**, porque **Asterion
todavía no aplica cambios de firewall**. No hay ningún comando `apply`.
Todo lo que existe es de solo lectura: descubre, analiza el riesgo, y te
avisa — nunca toca una regla. Ver `internal/safety/capability.go`:
ningún adapter (`ufw`, `ssh`, `reverse-proxy`, `tunnel`) declara la
capability `apply`, así que `safety.RequireSafeApply()` los rechazaría a
todos igual si algo intentara usarlos para aplicar. La forma de que este
escenario nunca ocurra vía Asterion es, literalmente, no tener todavía el
código que podría causarlo.

### `asterion local doctor` — ahora con SSH y análisis de riesgo

```bash
asterion local doctor
```

Además de lo que ya hacía (puerto de la app, reverse proxy, tunnel,
firewall detectado), ahora descubre de verdad:

- **SSH**: si el servicio está activo, en qué puerto — *nunca asume
  22/tcp*: lee `sshd -T` si está disponible, si no las directivas `Port`
  de `sshd_config`/`sshd_config.d/*.conf`, y solo si no encuentra ninguna
  directiva explícita reporta 22 como el default de OpenSSH documentado
  (marcado como tal, no como algo confirmado) — más sesiones activas
  (`who`) y si el propio proceso de Asterion está corriendo sobre SSH.
- **Red**: interfaces, IPs, ruta por defecto, DNS, puertos escuchando
  (TCP/UDP) — vía `ip`/`ss`, sin dependencias nuevas.
- **Firewall, de verdad**: ya no solo "¿está instalado?" — intenta leer el
  estado real (`ufw status verbose` / `nft list ruleset` / `iptables -L`).
  En Linux esto necesita root; si no lo tiene, el reporte dice
  explícitamente *"no se pudo leer, correr con sudo"* — **nunca** interpreta
  "no pude leer las reglas" como "no hay reglas". Confundir esas dos cosas
  sería exactamente el tipo de falso negativo que causa un bloqueo.
- **Risk Analysis de SSH** (`internal/runtime/risk.go`, probado con tests
  reales en `risk_test.go`): combina lo de arriba en un nivel —
  `low`/`medium`/`high`/`critical`/`unknown`. Ejemplo real: firewall activo
  y sin una regla ALLOW para el puerto SSH detectado → `critical`,
  agravado si la sesión actual de Asterion es esa misma conexión SSH. Si
  no se pudo leer el firewall → `unknown`, nunca `low`.

### `asterion firewall plan` — planificación, nunca aplicación

```bash
asterion firewall plan
```

100% de lectura: junta el descubrimiento de SSH + firewall + reverse proxy
de arriba y arma una propuesta (política por defecto sugerida + qué
puertos habría que exceptuar) — el formato del spec de referencia
("CURRENT STATE / PROPOSED CHANGE / RISK / PROTECTED SERVICES / ROLLBACK").
`rollback_available` y `apply_available` en la salida son siempre `false`
hoy, calculados desde las capabilities reales del `UFWAdapter` — no un
texto fijo, si el día de mañana se agrega `apply` con `rollback`, este
comando lo va a reflejar solo con que el adapter declare esas capabilities.

### Capability System (`internal/safety/`)

Cada adapter de infraestructura local declara qué sabe hacer, igual que ya
hacían los Provider Adapters de nube con `internal/capabilities`:

```bash
asterion local status   # incluye "safety_capabilities" por adapter
```

4 de los 5 adapters (`ufw`, `ssh`, `reverse-proxy`, `tunnel`) declaran
únicamente `detect`/`inspect`/`plan` — `apply`/`verify`/`rollback` están
ausentes del mapa (no en `false`: ausentes, para que quede explícito en
el JSON que ni se intentaron). La regla dura, en código, no solo en
comentario: `safety.RequireSafeApply()` rechaza cualquier intento de
`apply` si el adapter no declaró también `rollback` — un adapter nunca
puede aplicar un cambio que no sepa deshacer. El quinto,
`osuser` (ver más abajo), es el primero que declara los 6 de verdad.

### Aprovisionamiento de usuarios de sistema (`asterion local user`)

El problema que esto resuelve: crear una instancia con Asterion (en
cualquier proveedor) no dejaba ninguna forma uniforme de crear un usuario
del sistema operativo dentro de ella — había que entrar por SSH a mano, y
cada proveedor/distro puede tener matices distintos de `useradd`/sudo.
`internal/osuser` es el motor único (Go, sin dependencias nuevas — hasta
la generación de claves SSH es `crypto/ed25519` puro) que resuelve esto
siempre igual: crear el usuario, instalar su clave SSH, agregarlo a
grupos, configurar sudo, y devolver un resultado estructurado.

```bash
asterion local user create deploy --level admin --generate-key
# CURRENT STATE / PROPOSED CHANGE (mismo formato que 'firewall plan') — pide confirmar antes de aplicar
asterion local user list
asterion local user remove deploy
```

- **3 niveles fijos v1** (sin editor de políticas custom todavía):
  `admin` (grupo `sudo`, sudo sin contraseña), `operador` (grupo `docker`,
  sudo limitado a `systemctl restart/status`/`journalctl`), `solo_lectura`
  (sin sudo). Asume Debian/Ubuntu — otra distro devuelve un error
  explícito en vez de adivinar nombres de grupo.
- **`OSUserAdapter` es el primer adapter de `internal/safety` que declara
  `apply` Y `rollback` de verdad.** Cada `Apply` calcula y guarda un
  `Diff` exacto (qué grupos agregó, si el usuario ya existía, la línea de
  SSH que instaló); `Rollback` revierte **exactamente eso** — si el
  usuario ya existía antes, nunca se borra, solo se le saca lo que este
  comando le agregó; si es nuevo, se borra entero (`userdel -r`) incluido
  el drop-in de `/etc/sudoers.d/`, que `userdel` por sí solo no toca (bug
  real encontrado y corregido durante la verificación de esta feature).
- Nunca escribe un `/etc/sudoers.d/*` sin pasar antes por `visudo -c` — si
  la regla generada no valida, no se instala nada.
- `asterion local status` suma `os_user_support: {supported, reason}` —
  el único chequeo *en vivo* de si ESTA máquina puede de verdad
  administrar usuarios (distro soportada + corriendo como root), a
  diferencia de `safety_capabilities` (que declara qué sabe hacer el
  código, siempre igual sin importar la máquina).
- **Mismo motor, tres caminos de entrada**: acá mismo (`asterion local
  user`, en la propia instancia), por SSH desde Asterion Cloud (una
  reimplementación en Python del mismo contrato de `Diff`, ver
  `asterion-cloud/backend/app/services/osuser_service.py`), o por el
  Agent remoto (ver "El Agent" más abajo) — nunca una lógica distinta
  según quién lo pida.
- Probado en vivo contra contenedores Debian descartables (nunca contra
  una máquina real): creación admin/operador, con clave pegada y
  generada, rollback exacto de un usuario preexistente vs. uno nuevo, y
  el pipeline completo del Agent (ver abajo) de punta a punta.

### Asterion Lab (`asterion lab ...` / `asterion vm ...` / `asterion container ...` / `asterion images ...`)

Laboratorios de infraestructura reproducibles desde la terminal: VMs QEMU
reales y/o contenedores Docker reales, definidos en el mismo YAML, con
red privada propia — pensado sobre todo para poder probar una regla de
firewall de verdad (instalarla, aplicarla, confirmar que bloquea lo que
tiene que bloquear) o una imagen Docker propia antes de siquiera pensar
en aplicar/publicar eso contra algo real (ver "Infrastructure Safety Lab"
más abajo: esa es justamente la razón de ser de este componente).

**Cómo se conecta con este repo.** Todo lo de arriba se invoca desde acá
mismo — `asterion lab ...` es un comando más del binario `asterion`
(`cmd/asterion/lab.go`, `vm.go`, `container.go`, `images.go`), no un
programa aparte que haya que instalar o correr por separado. Lo que sí
está separado es *dónde vive la lógica*: todo el motor real (QEMU, VDE,
QMP, Docker, YAML, estado) es el módulo Go `asterion-lab`, un repositorio
propio, hermano de este (`asterion-core`) — **tienen que estar clonados
uno al lado del otro** (mismo directorio padre) para que esto compile,
porque `asterion-core/go.mod` lo referencia por ruta relativa
(`replace asterion-lab => ../asterion-lab`, ya que `asterion-lab` no está
publicado en ningún registry de Go). Es la misma idea que ya usa
`asterion-shared` del lado Python entre este repo y `asterion-cloud`: un
módulo compartido, en su propio repositorio, consumido por más de un
proyecto. Ver el README de `asterion-lab` para el detalle de su
arquitectura interna (paquetes `spec`, `store`, `qemu`, `docker`,
`network`, `firewall`, `qmp`, `sshexec`, `image`, `cloudinit`, `testrun`,
`process`, `cmderr`).

**Comandos disponibles, completos:**

```bash
# Laboratorio (crea/arranca/para/destruye VMs y contenedores juntos)
asterion lab create <archivo.yaml>      # provisiona (no arranca)
asterion lab start <nombre>             # arranca todo, espera SSH/Docker, aplica firewall
asterion lab stop <nombre>              # para sin borrar nada
asterion lab destroy <nombre>           # para y borra todo
asterion lab list                       # todos los laboratorios conocidos
asterion lab status <nombre>            # estado real (reconciliado contra procesos/containers)
asterion lab test <nombre>              # corre 'tests:' contra VMs y contenedores
asterion lab run <archivo.yaml>         # create + start + test + destroy en un solo comando

# VMs (backend QEMU)
asterion vm list                        # todas las VMs de todos los laboratorios
asterion vm ssh <lab> <vm>              # sesión interactiva
asterion vm exec <lab> <vm> <cmd>       # un comando puntual, por SSH
asterion vm clone <lab> <vm> <nuevo>    # nueva VM a partir del disco actual — en caliente si sigue corriendo
asterion vm snapshot create/restore/delete/list <lab> <vm> [<nombre>]  # en caliente vía QMP si corre

# Contenedores (backend Docker)
asterion container list                 # todos los contenedores de todos los laboratorios
asterion container exec <lab> <c> <cmd> # un comando puntual, vía docker exec
asterion container logs <lab> <c>       # logs del contenedor

# Catálogo de versiones de imágenes Docker (por usuario, no por laboratorio)
asterion images list                    # imágenes conocidas, con su digest real
asterion images pull <imagen>           # descarga y registra la versión
asterion images remove <imagen>         # borra de Docker y del catálogo
asterion images remove <imagen> --forget-only  # solo saca del catálogo, deja la imagen en Docker
```

```yaml
# firewall-lab.yaml
apiVersion: asterion.dev/v1
kind: Lab
name: firewall-basico
network:
  name: lab-net
  cidr: 10.10.0.0/24
vms:
  - name: server
    image: ubuntu-24.04
    ip: 10.10.0.10
    firewall:
      backend: ufw
      rules:
        - {action: allow, port: 22}
        - {action: deny, port: 8080}
  - name: client
    image: alpine-3.20
    ip: 10.10.0.11
tests:
  - name: "22 sigue permitido"
    vm: client
    run: "nc -zvw3 10.10.0.10 22"
    expect: {exit_code: 0}
  - name: "8080 queda bloqueado"
    vm: client
    run: "nc -zvw3 10.10.0.10 8080"
    expect: {exit_code: 1}
```

```bash
asterion lab create firewall-lab.yaml   # provisiona los discos + cloud-init (no arranca)
asterion lab start firewall-basico      # arranca las VMs, espera SSH, aplica ufw
asterion lab test firewall-basico       # corre 'tests:' y compara contra 'expect'
asterion lab destroy firewall-basico    # para y borra todo — discos, seeds, logs, clave SSH

asterion lab run firewall-lab.yaml      # create + start + test + destroy en un solo comando

asterion vm ssh firewall-basico server        # sesión interactiva
asterion vm exec firewall-basico server "..."  # un comando puntual
asterion vm clone firewall-basico server backup  # nueva VM a partir del disco actual (backing file, instantáneo)
asterion vm snapshot create firewall-basico server antes-de-x
```

**Estado real, probado en vivo (no en teoría)**: contra macOS/arm64 con
HVF, de punta a punta — boot de Ubuntu 24.04 vía cloud-init en ~9s, disco
overlay copy-on-write sobre la imagen base (nunca se reinstala el SO), red
compartida entre cualquier cantidad de VMs vía un switch VDE propio (ver
más abajo — probado con 3), `ufw` instalado y habilitado por SSH de
verdad, y confirmado que el puerto bloqueado da timeout mientras el
permitido sigue abierto, incluso con 3 VMs en la misma red. El ejemplo de
arriba es literal — es el YAML que se corrió para probar esto, no uno
ilustrativo.

**Confirmado también en Linux nativo, con KVM**: el mismo YAML, el mismo
flujo de punta a punta (`lab create` → `lab start` → `lab test` → `lab
destroy`), corrido de verdad contra una máquina Linux real con `/dev/kvm`
accesible — aceleración `kvm` activa, firmware AAVMF/OVMF encontrado por
las rutas de Debian/Ubuntu/Fedora, seed de cloud-init armado con
`genisoimage`/`mkisofs`/`xorriso` (el equivalente Linux de `hdiutil`, que
es exclusivo de macOS), red VDE entre VMs, y la misma regla `ufw` real
aplicada por SSH bloqueando/permitiendo el puerto correcto. Ya no es "el
código está escrito" — corre igual que en macOS/HVF.

**Es su propio módulo Go** (`asterion-lab/`, carpeta hermana de
`asterion-core/`, no un paquete interno) — la razón es puramente de
escala: red, firewall, snapshots, imágenes y orquestación de VMs son,
cada una, suficiente superficie como para merecer su propio paquete en
vez de vivir todas juntas en `internal/lab`. `asterion-core/go.mod` lo
referencia por ruta local (`replace asterion-lab => ../asterion-lab`) —
mismo criterio que `asterion-shared` del lado Python (editable install
compartido entre `asterion-core/backend-core` y `asterion-cloud/backend`).
El CLI (`cmd/asterion/lab.go`, `cmd/asterion/vm.go`) lo importa como
cualquier otra dependencia — los comandos (`asterion lab ...`,
`asterion vm ...`) no cambiaron.

Dentro de `asterion-lab/`, cada paquete tiene una sola responsabilidad y
sin dependencias circulares: `spec` (el YAML — VMs y contenedores, sin
saber nada de QEMU ni Docker), `store` (estado persistido en
`~/.config/asterion/lab/labs/<id>/` — autocontenido, clonar
`~/.config/asterion/` alcanza para llevarse los laboratorios a otra
máquina), `image` (catálogo de imágenes base QEMU + caché en
`~/.config/asterion/lab/images/`), `cloudinit` (arma el seed — build tags
por SO: `hdiutil` en macOS, `genisoimage`/`mkisofs`/`xorriso` en Linux),
`network` (puertos, MACs, y el switch VDE compartido del laboratorio, ver
abajo), `qmp` (cliente QMP mínimo, sin dependencias de terceros, sobre el
socket unix del monitor de cada VM), `sshexec` (ejecutar comandos reales
en una VM, shell-out a `ssh` — mismo criterio que el resto del CLI: nunca
una librería nueva si el binario del sistema alcanza), `firewall` (aplica
`ufw` de verdad por SSH), `qemu` (construye y arranca el proceso QEMU,
build tags por SO para aceleración y firmware UEFI), **`docker`** (backend
de contenedores: shell-out a `docker`, sin SDK — pull con digest
resuelto, create/start/stop/exec/logs/rm, y el catálogo local de
versiones de imágenes), `process` (señales/detach de procesos del SO),
`cmderr` (errores de comandos externos con su salida real), `testrun`
(corre las aserciones de `tests:`, resolviendo el target contra VMs o
contenedores indistintamente). El paquete raíz (`lab.go`, `orchestrate.go`,
`clone.go`, `types.go`) es la capa de ensamblado: expone `CreateLab`/
`StartLab`/`StopLab`/`DestroyLab`/`CloneVM`/`SnapshotVM`/`ContainerExec`/
`ListDockerImages`/... como API pública — type aliases (`type LabState =
store.LabState`, etc.) para que quien lo importa siga viendo
`lab.LabState`, `lab.VMSpec`, `lab.ContainerSpec`, sin necesitar saber que
por dentro está organizado en subpaquetes.

**Backend Docker, probado en vivo**: instalé Colima (Docker Engine
Community corriendo en una VM liviana, sin Docker Desktop) específicamente
para poder probar esto contra un daemon real, mismo criterio que QEMU/VDE.
Probado: laboratorio solo de contenedores (nginx, con el puerto publicado
accesible desde el host de verdad), y un laboratorio **mixto** — una VM
QEMU (Alpine) y un contenedor Docker (Redis) al mismo tiempo, con
`asterion lab test` resolviendo cada aserción contra el backend que
corresponde según el nombre, sin que el YAML tenga que decir cuál es
cuál. El catálogo de versiones de imágenes (`asterion images ...`)
también se probó de punta a punta: pull con digest real capturado,
listado, "olvidar" sin borrar de Docker, y borrado real (`docker rmi`) —
confirmado con `docker images` antes y después de cada operación.

El backend Docker (`docker/docker.go`) no tiene ninguna pieza específica
de sistema operativo — todo pasa por el binario `docker` — y esto ya se
confirmó en Linux además de macOS: mismo laboratorio solo de contenedores
y mismo laboratorio mixto (VM QEMU + contenedor Docker) corridos de
verdad contra un daemon Docker real en una máquina Linux.

**Red de más de 2 VMs (VDE)**: la primera versión usaba `-netdev socket`
de QEMU (enlace punto a punto, un solo `listen` no acepta más de un peer)
y después se probó `-netdev socket,mcast=` (multicast UDP) como
reemplazo — en el papel es el mecanismo "estándar" de QEMU para esto, pero
en esta Mac nunca entregó un solo paquete entre dos procesos QEMU: se
confirmó con un sniffer UDP independiente, joineado exactamente al mismo
grupo/puerto que `lsof` mostraba bindeado en los procesos QEMU, escuchando
durante 8 pings consecutivos del guest — cero paquetes recibidos. Se
descartó por no funcionar, no por preferencia. La solución real es
`-netdev vde,sock=<dir>`: Asterion levanta su propio `vde_switch` (switch
de software VDE, un puerto por VM, sin bridge ni root) por laboratorio,
uno por cada `asterion lab start`, y lo apaga en `stop`/`destroy`. Probado
en vivo con 3 VMs (1 Ubuntu + 2 Alpine): ping entre las tres, conexión TCP
directa entre dos VMs cliente (no solo hacia el server), y una regla `ufw`
real bloqueando/permitiendo el puerto correcto en las tres a la vez.
Requiere el binario `vde_switch` (`brew install vde` en macOS, `apt
install vde2` en Debian/Ubuntu) — se comprueba antes de crear cualquier
laboratorio de 2+ VMs, mismo criterio que `QEMUAvailable()`.

**Snapshots y clones en caliente (QMP)**: cada VM arranca con su propio
monitor QMP en un socket unix (`-qmp unix:<path>,server=on,wait=off`,
reemplazó el `-monitor none` sin reemplazo que había antes). El paquete
`qmp` es un cliente QMP mínimo hecho a mano (JSON por líneas sobre el
socket, sin librería de terceros — todo el módulo asterion-lab solo
depende de yaml.v3). El socket vive en `/tmp` (`qmp.NewSocketPath`), no
bajo `~/Library/Application Support/asterion/...` como el resto del
estado del laboratorio — encontrado en vivo: un socket unix tiene un
límite de ~104 bytes en macOS para su path completo, y anidarlo bajo el
directorio de datos (`.../lab/labs/<id>/vms/<nombre>/qmp.sock`) se pasaba
de eso apenas el nombre de la VM no era trivial — clonar una VM con un
nombre un poco largo fallaba con "SSH nunca respondió" sin ningún otro
indicio, porque QEMU ni siquiera llegaba a arrancar ("UNIX socket path
... is too long", visible solo corriendo `qemu-system-*` a mano con
`stderr` capturado). Mismo motivo por el que Docker, ssh-agent y Postgres
ponen sus sockets en `/tmp` en vez del directorio de datos del usuario.
Con la VM corriendo:
- `vm snapshot create/restore/delete` usan `savevm`/`loadvm`/`delvm` del
  monitor HMP clásico vía `human-monitor-command` — capturan CPU + RAM +
  disco completos, sin apagar la VM. Probado en vivo: marcar un archivo,
  snapshot, cambiar el archivo, restaurar, confirmar que volvió al valor
  original y que el `uptime` se reinició (la VM realmente volvió a ese
  instante).
- `vm clone` de una VM corriendo usa QMP `blockdev-snapshot-sync` para
  congelar su disco actual (la VM sigue escribiendo a un overlay nuevo
  desde ese instante, sin pausar) y clona a partir del archivo ya
  congelado. Antes de congelar corre `sync` por SSH dentro del guest —
  necesario porque `blockdev-snapshot-sync` congela el disco pero no la
  RAM: sin el sync, una escritura reciente que todavía estuviera solo en
  el page cache del guest no aparecía en el clon (encontrado en vivo,
  reproducido y confirmado antes de agregar el sync automático). No es
  consistencia de aplicación completa (para eso haría falta
  `qemu-guest-agent` con `fsfreeze`, no incluido), pero cubre el caso
  común sin esa dependencia extra. Probado en vivo con 4 clones sucesivos
  de la misma VM corriendo, cada uno independiente y con el estado
  correcto congelado en su momento, sin afectar nunca al origen.

Con la VM detenida, ambas operaciones siguen usando `qemu-img` directo
sobre el archivo (más simple, no necesita que el proceso esté vivo) — el
mismo comando (`vm snapshot create`, `vm clone`) funciona en los dos
casos, Asterion decide internamente cuál camino tomar.

**Qué falta, con precisión (para poder compilar/probar los demás
adapters)**: Linux nativo (KVM) y Docker en Linux ya están confirmados en
vivo (ver arriba) — lo que queda es Windows y backends más allá de QEMU/
Docker.

- **Windows (WHPX)**: `qemu_windows.go` declara el flag de aceleración
  correcto pero `findFirmware` devuelve `ErrNotImplemented` — no se probó
  ninguna ruta de instalación de QEMU en Windows, y `cloudinit_windows.go`
  tampoco arma el seed todavía (no hay equivalente nativo a `hdiutil` sin
  pedir una herramienta aparte — candidatos: `oscdimg` del Windows ADK, o
  `mkisofs`/`xorriso` vía WSL/Chocolatey, ninguno evaluado). VDE también
  tiene build para Windows pero no se probó ahí.
- **Docker en Windows**: el backend Docker (`docker/docker.go`) no tiene
  ninguna pieza específica de sistema operativo — todo pasa por el
  binario `docker`, así que en principio debería funcionar igual con
  Docker instalado ahí, pero todavía no se probó en Windows.
- **Backends más allá de QEMU y Docker** (Hyper-V, Apple Virtualization
  Framework, o backends cloud vía adapters — AWS/Azure/GCP/OCI): el mismo
  YAML de laboratorio ejecutándose contra infraestructura remota es la
  visión a largo plazo del spec, pero hoy todo asume procesos/contenedores
  locales — llevar esto a un backend remoto es un cambio de diseño grande,
  no una extensión chica.
- **Imágenes base QEMU**: el catálogo (`image/image.go`) hoy tiene 3
  entradas (`ubuntu-24.04`, `ubuntu-22.04`, `alpine-3.20`) para arm64/amd64
  — agregar una imagen nueva es una entrada más en `knownImages`, sin
  tocar el resto.

### Multi-nube: firewall del proveedor vs. firewall del sistema operativo

El spec de referencia también pide distinguir `Provider Network Policy`
(Security Lists/NSGs de OCI, Security Groups de AWS, NSG de Azure,
firewall de GCP) de `Host Firewall` (ufw/nftables/iptables) y
`Service Listener` (qué puerto abre la propia aplicación) — UFW nunca es
"toda la conectividad". Hoy `internal/safety` solo modela la capa de
Host Firewall; la capa de Provider Network Policy requeriría llamar a la
API real de cada proveedor con credenciales reales, exactamente la misma
limitación que ya tienen los Provider Adapters de aprovisionamiento (ver
"Estado actual" más abajo) — se documenta como dependencia explícita, no
se simula.

## Asterion Language

La capa declarativa nativa del ecosistema — describir infraestructura como
`Provider.aws.instance(image="ubuntu-24.04", cpu=4, memory=8GB)` en vez de
una secuencia de comandos. Vive en el repo hermano
[`asterion-language`](https://github.com/Tarafagat/asterion-language)
(mismo criterio de `replace` en `go.mod` que `asterion-lab` y
`asterion-plugin-contract`).

```bash
asterion language check main.asterion   # lexer + parser + semantic — nunca toca infraestructura
asterion language apply main.asterion --credentials-file sa.json --dry-run   # compila y muestra qué se crearía
asterion language apply main.asterion --credentials-file sa.json             # lo crea de verdad
```

**`check` valida, `apply` ya crea infraestructura real — para GCP.**
`apply` corre `check` primero (nunca aplica un archivo que no compila o no
pasa la validación semántica), compila con el paquete `providerspec` del
repo hermano (`Provider.gcp.instance(...)` → un spec propio, sin depender
de `internal/adapters` de este repo — son módulos Go independientes) y
llama de verdad a `internal/coreclient.CreateInstance`, que le pega al
mismo servicio de adapters que ya usan `asterion providers`/`asterion
capabilities` (`POST /adapters/{provider}/instances`). AWS/Azure/OCI dan
un diagnóstico claro (`ASTR403`, "todavía no soportado para apply") en vez
de fallar en silencio — sus adapters siguen siendo stubs
(`ErrNotImplemented`), y `plan` (un DAG real de varios recursos con orden
de dependencias) tampoco existe todavía: esta fase aplica un recurso a la
vez, en el orden en que aparece en el archivo. `check`/`apply` validan
capabilities de verdad: si el servicio de adapters (`cmd/asterion-core`,
el binario aparte) está corriendo, consultan sus capabilities reales por
HTTP (mismo canal que `asterion providers`/`asterion capabilities`); si
no, caen a un snapshot estático de referencia y lo dicen explícitamente en
la salida — nunca en silencio.

Verificado en vivo de punta a punta: `asterion language apply` contra una
service account real creó una instancia `e2-micro` de verdad en GCP,
confirmada con `ListInstances`, y borrada apenas se confirmó.

El mismo lenguaje tiene otros tres usos, cada uno un DSL separado (mismo
lexer/parser, su propio compilador chico — nunca pasan por el
`semantic.Analyzer` de infraestructura de arriba): `Contract.*` describe
el contrato de un plugin nuevo y compila a un `plugin.yaml`
(`asterion plugin from-asterion`, ver "Plugins de terceros" más arriba),
`System.*` declara un sistema de varios plugins interconectados
(`asterion plugin system apply/export/watch`, ver más arriba), y
`AGCA.*` declara una inteligencia cognitiva de Asterion Graph Cognitive
Architecture (`asterion graph validate/inspect/run/bot run`, ver más
abajo). Ver `asterion-language/spec/grammar.md` para la gramática de
los cuatro.

Ver el README de `asterion-language` para la especificación completa
(gramática, códigos de diagnóstico `ASTRnnn`) y por qué la arquitectura
quedó así.

## Asterion Graph Cognitive Architecture (AGCA): `asterion graph`

Repo hermano
[`asterion-graph-cognitive-architecture`](https://github.com/Tarafagat/asterion-graph-cognitive-architecture)
(mismo criterio de `replace` en `go.mod` que `asterion-lab`/
`asterion-language`/`asterion-plugin-contract`) — implementa la propuesta
de investigación "Camino a la AGI": un Cognitive Graph, neuronas
intercambiables, agentes/swarms, memoria/experiencia y el sistema de
Plugins cooperando como una sola inteligencia, declarada desde un
`.asterion` con el DSL `AGCA.*` (ver "Asterion Language" más abajo y
`asterion-language/spec/grammar.md` § "DSL de inteligencia cognitiva").

```bash
asterion graph validate ./company.asterion   # parsea + compila, nunca construye ni corre nada
asterion graph inspect ./company.asterion    # construye la Intelligence completa y muestra su estado (grafo, neuronas, swarms, agentes, capabilities, bots)
asterion graph run ./company.asterion --goal "necesito consultar el inventario" --capability classification
asterion graph bot run ./company.asterion --bot admin_bot   # sesión de terminal: una línea, un goal

# Capa de Experience (Segundo Principio de AGI de AGCA):
asterion graph act ./company.asterion --goal "buscar la serie histórica" --intent search_series --agent analyst
asterion graph decisions ./company.asterion            # decisiones ya tomadas (persisten entre corridas)
asterion graph explain ./company.asterion <decision-id>  # candidatos, scores, descartes con motivo, política, certeza
asterion graph experience ./company.asterion [id]      # qué se esperaba, qué pasó, cómo cambió la certeza
```

**El Segundo Principio de AGI de AGCA** — *"AGCA aprende cuando los
resultados de sus interacciones con un World modifican la certeza con la
que seleccionará capacidades frente a estados futuros semejantes del
World"* — está implementado de verdad y verificado en vivo: tres actos
exitosos sobre el mismo contexto llevan la certeza de 0.500 a 0.774, y
el score de la decisión sube con ella. La certeza vive por
`(capability, contexto)`: una experiencia en un World nunca contamina la
certeza de otro.

**Nada de esto puede ejecutar código arbitrario.** Todo lo que una
Intelligence puede hacer sobre un World está declarado como capability de
Tool (`Tool.define(...)`/`Tool.capability(...)` en Asterion Language),
con contrato explícito (`effects`, `requires`, `guarantees`). AGCA
selecciona un `CapabilityID`; el runtime lo resuelve contra un handler
registrado de antemano. No existe ninguna ruta hacia `eval`, shell, SQL
crudo o un endpoint arbitrario: una Tool de base de datos puede usar SQL
por dentro, pero AGCA solo conoce `inventory.get_stock`. Además,
`AGCA.agent(allow=[...], deny=[...])` acota qué puede usar cada agente
(deny-by-default: "Tool instalada ≠ Tool accesible"), y el pipeline
verifica políticas y permisos ANTES de resolver el handler:

```text
Decision -> Policy Check -> Agent Permission Check -> Tool Contract
  -> Requirements -> Handler -> Result -> Evaluation -> Experience
  -> Confidence Update
```

**Estado real, sin adornos** (un subconjunto de los 16 milestones del
roadmap del paper, no los 16 completos — a propósito, siguiendo su
propia instrucción de no construir todas las capas a la vez):

- **Cognitive Graph real** — nodos/edges tipados, confianza,
  procedencia, versión por escritura, snapshots. En memoria (no persiste
  a disco todavía).
- **Neuron Registry real, con UNA neurona invocable de punta a punta**:
  `runtime.DeterministicClassifier`, una clasificación real por
  keywords (no un LLM) que el runtime siempre trae. Neuronas GGUF/
  remotas declaradas en el `.asterion` se registran y se listan (`asterion
  graph inspect` las muestra) pero quedan `Healthy: false` — sin backend
  real todavía, invocarlas da un error explícito en vez de una
  respuesta inventada.
- **Agent Scheduler real** — concurrencia acotada de verdad (goroutines
  + semáforo, confirmado con `go test -race`), nunca un proceso
  permanente por instancia declarada.
- **`Import(...)` une un archivo AGCA con un sistema de plugins ya
  declarado** (`System.plugin(...)`, ver "Plugins de terceros" más
  arriba): trae sus nombres de plugin para poder referenciarlos. Con
  route LOCAL (una carpeta ya presente en disco), su `plugin.yaml` real
  se lee y sus capabilities (`resources[].crud`+`actions[]`) y campos
  `secret: true` se DESCUBREN solos — `asterion graph inspect` los
  muestra, sin que el archivo AGCA tenga que declarar un
  `AGCA.secret(from=, field=)` manual solo para repetirlos. Ese campo
  sigue existiendo para el caso de un plugin de route git todavía sin
  clonar.
- **Capability Registry real como registro/matching en memoria**, con
  el descubrimiento de arriba como único poblador automático hoy —
  **todavía no conectado a plugins ya instalados/corriendo en esta
  misma máquina que no pasaron por un `Import(...)`** (ver "Plugins de
  terceros" más arriba): es un paso futuro explícito, no simulado.
- **Policy Engine real para lo que un contrato declara**:
  `AGCA.policy(deny="destructive")` veta una capability por sus effects
  antes de ejecutarla, y queda registrado en la Decision. Lo que sigue
  sin evaluarse es una condición arbitraria
  (`when="data.sensitivity>=confidential"` compila pero no se evalúa).
- **Sin Executive Agent todavía**: `--capability` en `graph run` y
  `--intent` en `graph act` son explícitos — nadie infiere todavía qué
  hace falta desde el goal en lenguaje natural.
- **Memoria persistente real**: decisiones, experiencias y certeza
  aprendida viven en `~/.config/asterion/agca/<intelligence>/` y
  sobreviven entre corridas del CLI.

Ver el README de `asterion-graph-cognitive-architecture` § "Roadmap
completo" para el estado real, milestone por milestone, de los 16
pasos que el paper define en su propio orden de implementación
recomendado — no una lista aparte, la misma fuente de verdad.

## Estado actual (honesto)

Los 5 adapters (AWS/Azure/GCP/OCI/Vercel) declaran capabilities reales y
están 100% cableados end-to-end (CLI → API de Asterion → asterion-core →
adapter). AWS/Azure/OCI no llaman todavía al SDK real del proveedor —
cada método `Create*` y `List*` (descubrimiento de recursos existentes,
ver capability `Discovery`) devuelve `adapters.ErrNotImplemented`. No hay
credenciales reales de esos proveedores disponibles para probar esa
integración de punta a punta, y publicar una llamada real sin poder
probarla es peor que no tenerla. GCP y Vercel son las excepciones
parciales, cada una con credenciales reales para probarla en vivo:
- **GCP**: autenticación real (OAuth2 JWT-bearer, RFC 7523 — firmado con
  `crypto/rsa` puro, sin SDK), `ListInstances` real vía Compute Engine
  `aggregatedList`, y **`CreateInstance` real** — el primer método
  `Create*` de todo el sistema de adapters que crea infraestructura de
  verdad, no solo la descubre (`internal/adapters/gcp`). `instances.insert`
  devuelve una Operation asíncrona; `operations.go` la sondea hasta `DONE`
  con un error claro si falla (no solo timeout) — pieza que no existía en
  ningún lado del código antes de esto. Verificado en vivo: creó, confirmó
  y borró una `e2-micro` real. Las otras tres `List*` siguen
  `ErrNotImplemented`.
- **Vercel**: `ListInstances` real (`GET /v9/projects`) y `GetCostReport`
  real (`GET /v1/billing/charges`, formato FOCUS v1.3) — ver
  `internal/adapters/vercel`. El resto (`CreateInstance` y las otras tres
  `List*`) sigue `ErrNotImplemented`, porque Vercel no tiene VPCs/bases de
  datos gestionadas/buckets en el sentido que modela este contrato.

De los 45 métodos `Create*`/`List*`/`GetCostReport` entre los 5 adapters,
4 llaman de verdad a una API real hoy (`GCP.ListInstances`,
`GCP.CreateInstance`, `Vercel.ListInstances`, `Vercel.GetCostReport`) — el
contrato
(`ProviderAdapter`, specs, capabilities) ya está listo para que el resto
se agregue adapter por adapter sin tocar nada más del sistema.

`asterion local` y `agent-run` (internal/sysinfo) solo leen datos reales en
Linux (/proc, /sys) — en otros sistemas operativos devuelven un error claro
en vez de un dato inventado. La detección física/VM/contenedor es una
heurística de mejor esfuerzo (mira /.dockerenv, /proc/1/cgroup y DMI): si
no puede confirmarlo, devuelve "unknown" en vez de adivinar. Confirmado en
vivo contra una máquina Linux real: CPU/RAM/disco/red con valores reales,
y la heurística de detección física/VM/contenedor devolviendo lo correcto
para ese entorno.

`asterion cloud install-agent` solo instala el servicio automáticamente en
Linux (systemd --user); en otros sistemas operativos te muestra el comando
para correrlo manualmente. Ya confirmado en vivo: el servicio queda
instalado y corriendo de verdad vía `systemd --user` en una máquina Linux
real, sobrevive a un logout/login, y `asterion agent-run` reporta
heartbeat contra Asterion Cloud desde ahí. El enrolamiento en sentido
inverso — una
instancia que nace en Cloud (creada por el motor de aprovisionamiento o
desde la web) y después instala el agente en una máquina nueva — todavía
no tiene comando propio; hoy el flujo cableado es local → cloud.

`backend-core`/`frontend-core` (el dashboard local) están probados de
punta a punta: login gateado por email, métricas reales vía `psutil`,
costo estimado con la tabla pública embebida, y `asterion local serve`
levantando el proceso real y sirviendo el build. Lo que falta: el refresco
de precios en vivo (`GET /pricing` de Cloud) solo se probó con la llamada
HTTP en aislado, no con una sesión real de `asterion cloud login` de punta
a punta contra un backend de Cloud corriendo; y `asterion local serve` no
instala `backend-core` como servicio de fondo (a diferencia de
`install-agent`) — hoy es un proceso en primer plano que corres cuando lo
necesitás.

**Runtime Engine (`internal/runtime/`) y heartbeat del Agent** — probados
de punta a punta contra la máquina real (detectó de verdad systemd/ufw/
iptables/nftables instalados acá) y contra la base de datos real
(`agent_status`, umbrales online/stale/offline verificados con timestamps
reales). Es, a propósito, **solo la mitad del diseño del prompt de
referencia** ("ASTERION RUNTIME + AGENT"): la parte de **detección** está
completa (Environment Discovery, doctor, config persistente, heartbeat,
panel de Agent en Cloud). Lo que ese mismo documento pide y **no** está
construido todavía — deliberadamente, no por descuido:

- **Adapters que modifican de verdad** el firewall, el reverse proxy
  (Nginx/Caddy/Apache), el tunnel (Cloudflare/Tailscale) o TLS de la
  máquina del usuario. Hoy el Runtime Engine solo *detecta* qué hay
  instalado — aplicar cambios reales sobre la infraestructura de red de
  alguien sin haber probado esos adapters de punta a punta sería peor que
  no tenerlos, igual que pasa con los Provider Adapters de nube.
- **`asterion local repair`/`rollback`**: no tienen sentido sin que exista
  antes algo que Asterion haya aplicado — son la fase siguiente a los
  adapters de arriba.
- **Protocolo de administración remota — parcial, no el spec completo**
  (Cloud → revisión de configuración firmada → Agent → Runtime Engine →
  aplicar → verificar, spec §31-37): el Agent **ya puede** recibir y
  ejecutar órdenes desde Cloud (el heartbeat trae `pending_jobs`, ver "El
  Agent" más arriba), pero acotado a un solo `job_type`
  (`os_user_manage`) y sin firma criptográfica de la orden — el
  interruptor + rol por instancia (`remote_management_enabled` +
  `allowed_job_types`, ver `asterion-cloud/README.md`) es el control de
  acceso hoy, no una firma verificable. Lo que sigue faltando del spec
  completo: firewall/reverse-proxy/tunnel/TLS de la máquina como
  `job_type` adicionales (bloqueados, de nuevo, por que esos adapters
  todavía no declaran `apply`), y la firma criptográfica de cada orden.
- **Multi-usuario del dashboard local** (Owner/Admin/Operator/Viewer con
  sesiones propias): `local serve` sigue siendo de un solo usuario, gateado
  al email de `asterion cloud login` — construir RBAC local es un cambio
  de diseño grande sobre `backend-core/app/auth.py`, no una extensión
  chica.
- **Desired State vs Actual State con drift detection**: no hay nada que
  reconciliar todavía porque Cloud no aplica configuración remota (ver
  arriba).

**`asterion doctor`/`asterion import`/`asterion mcp`** — probados en vivo
de punta a punta, con bugs reales encontrados y corregidos en el proceso
(no solo `go build`): `doctor` contra un plugin real con un `.env`
commiteado a propósito (lo detectó), un desajuste de versión de Go real,
y una base MySQL real con su versión consultada con la credencial ya
resuelta del plugin; `import` contra dos proyectos sintéticos completos
(Node+Postgres+Redis con Dockerfile/docker-compose/prisma, y Python con
Procfile + variables sueltas `DB_*`) cuyo `app.asterion` generado se
compiló de verdad con el mismo compilador que usa `plugin from-asterion`
(no solo "parece bien formado"); `mcp serve` conversado de punta a punta
por JSON-RPC real (no solo unit tests) incluyendo `create_environment`
contra un Postgres/Redis/MySQL reales de esta máquina, con el caso límite
real de un Redis ya ocupado por algo que pide una contraseña que no se
tiene — ahí cae a levantar uno propio en un puerto libre en vez de
quedarse trabado.

Limitaciones conocidas, explícitas a propósito:
- `deploy_preview` (la tool MCP) solo sabe `target="local"` — ningún
  despliegue a un proveedor de nube todavía, mismo criterio que los
  adapters `aws`/`azure` ("publicar una llamada real sin probarla sería
  peor que no tenerla").
- La detección de credenciales de nube en `doctor`/`deploy_preview` es
  presencia de archivo/variable de entorno (lo que ese CLI dejaría tras un
  login) — nunca una prueba de que esas credenciales sirven de verdad.
- `import` detecta Node y Rust como lenguaje de backend, pero
  `plugin build` solo sabe compilar `go` y `python` hoy — un backend Node
  importado necesita sus dependencias instaladas a mano (`npm ci`) antes
  de `plugin start`; el `app.asterion` generado lo deja dicho en un `⚠`,
  no lo oculta.
- `run_tests` (la tool MCP) solo conoce la convención de `go`/`pytest` —
  un plugin Node con `scripts.test` en su `package.json` todavía no tiene
  un camino cableado ahí.

## Licencia

Apache License 2.0 — texto completo en [LICENSE](LICENSE).

Todo lo que vive en este repo (CLI, Remote Agent, motor de Provider
Adapters, sistema de plugins, `backend-core`/`frontend-core`) es
permisivo a propósito: cuanto más fácil sea confiar en el Agent y
construir sobre el SDK de plugins, más rápido crece el ecosistema — no
hay nada acá que Asterion necesite proteger de una reutilización comercial
de terceros.

Asterion Cloud (repo `asterion-cloud`) usa una licencia distinta, AGPLv3,
justamente porque ahí sí hay algo que proteger: sin esa cláusula, cualquiera
podría tomar el control plane, ofrecerlo como servicio a sus propios
clientes, y competir con Asterion Cloud sin devolver nada al proyecto —
como le pasó a MongoDB con AWS antes de que existiera SSPL. AGPL no le pone
techo a nadie que se instale Asterion Cloud para uso interno propio (eso
sigue siendo gratis y sin límites, ver "Self-hosting" arriba); el
requisito de compartir el código modificado solo se activa si se lo ofrece
como servicio a usuarios externos — que es exactamente el escenario que se
quiere desalentar.
