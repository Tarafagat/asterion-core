package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Tarafagat/asterion-plugin-contract/sdk/go/scaffold"

	"asterion-core/internal/apiclient"
	"asterion-core/internal/plugins"
)

// pluginsCmd administra el ciclo de vida de plugins de terceros: instalar
// (git clone + validar plugin.yaml), arrancar/parar (proceso propio, puerto
// propio), configurar (guardado cifrado en esta máquina), y conectar a un
// proyecto de Asterion Cloud. list/status siempre imprimen JSON — es lo que
// consume backend-core/app/plugin_bridge.py para mostrarlos en el
// dashboard, mismo patrón que 'asterion local status'/'doctor'.
//
// El root ADEMÁS tiene su propio RunE (pluginCallRunE): si el primer
// argumento no matchea ninguno de los subcomandos de abajo, cobra cae acá
// — es lo que habilita 'asterion plugin <nombre> <instrucción>' para
// invocar una action declarada en el plugin.yaml del plugin, sin pasar
// por el panel embebido del dashboard. Contrapartida documentada en
// pluginCallActionCmd: un plugin que se llamara igual que un subcomando
// fijo (ej. "list") queda inalcanzable por este camino.
func pluginsCmd() *cobra.Command {
	var dataFlag string
	var paramFlags []string

	root := &cobra.Command{
		Use:   "plugin [nombre] [instrucción]",
		Short: "Instala y administra plugins de terceros (integraciones que corren como proceso propio)",
		Long: "Además de los subcomandos de abajo: 'asterion plugin <nombre> <instrucción>' invoca una\n" +
			"action declarada en el plugin.yaml de ese plugin (ver 'asterion plugin <nombre>' sin más\n" +
			"argumentos para listar las disponibles) — pega directo a su API en 127.0.0.1, sin pasar\n" +
			"por el dashboard. Un plugin llamado igual que un subcomando fijo (list, start, ...) no es\n" +
			"alcanzable por este camino.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return pluginCallAction(args, dataFlag, paramFlags)
		},
	}
	root.Flags().StringVar(&dataFlag, "data", "", "Body JSON para la instrucción (ej. --data '{\"id\":123}')")
	root.Flags().StringArrayVar(&paramFlags, "param", nil, "Sustituye {clave} en el endpoint declarado — repetible (ej. --param id=123)")
	root.AddCommand(
		pluginInstallCmd(),
		pluginListCmd(),
		pluginFindCmd(),
		pluginStatusCmd(),
		pluginBuildCmd(),
		pluginStartCmd(),
		pluginStopCmd(),
		pluginRestartCmd(),
		pluginLogsCmd(),
		pluginSystemCmd(),
		pluginExportCmd(),
		pluginRemoveCmd(),
		pluginSetMainCmd(),
		pluginUnsetMainCmd(),
		pluginSetServiceCmd(),
		pluginUnsetServiceCmd(),
		pluginConfigCmd(),
		pluginServicesCmd(),
		pluginConnectCmd(),
		pluginDisconnectCmd(),
		pluginInitCmd(),
		pluginValidateCmd(),
		pluginDevCmd(),
		pluginFromOpenAPICmd(),
		pluginFromAsterionCmd(),
		pluginUpdateCmd(),
	)
	return root
}

// pluginInitCmd genera el scaffold de un plugin nuevo que ya cumple el
// Asterion Plugin Contract — ver asterion-plugin-contract/sdk/go/scaffold.
func pluginInitCmd() *cobra.Command {
	var language, dir, description, author string
	cmd := &cobra.Command{
		Use:   "init <name>",
		Short: "Genera la estructura de un plugin nuevo que ya cumple el Asterion Plugin Contract",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if language != "go" {
				return fmt.Errorf("--language %q todavía no tiene scaffold — hoy solo 'go'", language)
			}
			name := args[0]
			outDir := dir
			if outDir == "" {
				outDir = name
			}
			if err := scaffold.Generate(outDir, scaffold.Options{Name: name, Description: description, Author: author}); err != nil {
				return err
			}
			fmt.Printf("✓ Plugin %q generado en %s\n\n", name, outDir)
			fmt.Printf("cd %s\ngo build -o %s .\nasterion plugin validate .\n", outDir, name)
			return nil
		},
	}
	cmd.Flags().StringVar(&language, "language", "go", "Lenguaje del scaffold (hoy: go)")
	cmd.Flags().StringVar(&dir, "dir", "", "Directorio de salida (default: el nombre del plugin)")
	cmd.Flags().StringVar(&description, "description", "", "Descripción para plugin.yaml/README.md")
	cmd.Flags().StringVar(&author, "author", "", "Autor para plugin.yaml")
	return cmd
}

// pluginValidateCmd corre el validador completo del contrato (estructura +
// que los archivos referenciados por ruta relativa existan) sobre un
// directorio local — no requiere que el plugin esté instalado.
func pluginValidateCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "validate <dir>",
		Short: "Valida que un plugin.yaml (y lo que referencia) cumple el Asterion Plugin Contract",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manifest, err := plugins.ValidateManifestDir(args[0])
			if err != nil {
				return err
			}
			if asJSON {
				printJSON(manifest)
				return nil
			}
			fmt.Printf("✓ %s cumple el Asterion Plugin Contract (%s)\n", args[0], manifest.ContractVersion)
			fmt.Printf("  %s — v%s\n", manifest.Name, manifest.Version)
			if len(manifest.Resources) > 0 {
				fmt.Printf("  resources: %d\n", len(manifest.Resources))
			}
			if len(manifest.Actions) > 0 {
				fmt.Printf("  actions: %d\n", len(manifest.Actions))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el manifiesto validado como JSON en vez de texto")
	return cmd
}

func pluginInstallCmd() *cobra.Command {
	var name string
	var asJSON bool
	var link bool
	cmd := &cobra.Command{
		Use:   "install <repo-url-o-carpeta>",
		Short: "Instala un plugin clonando su repo, o con --link, registra una carpeta local tal cual (sin copiarla)",
		Long: "Sin --link: clona <repo-url> (público o privado — usa tus credenciales de git) a\n" +
			"~/.config/asterion/plugins/repos/<name>.\n\n" +
			"Con --link: NO clona ni copia nada — registra la carpeta indicada tal cual está,\n" +
			"pensado para desarrollar (o simplemente probar) un plugin privado sin publicarlo a\n" +
			"ningún repo, ni siquiera tener uno local. Los cambios que hagas en el código se ven\n" +
			"la próxima vez que lo arranques (lo compilas manualmente, Asterion nunca compila nada). Por\n" +
			"seguridad, 'asterion plugin remove' de un plugin --link NUNCA borra la carpeta —\n" +
			"solo lo desregistra.\n\n" +
			"De paso deja lista ~/.config/asterion/plugins/repos/asterion-plugin-contract (clonada\n" +
			"si hace falta) — todo plugin en Go la necesita para compilar, sea instalado con --link\n" +
			"o no. Si eso falla acá (sin red en este momento puntual, por ejemplo), no corta el\n" +
			"install: 'asterion plugin build' lo reintenta solo.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			installed, err := plugins.Install(args[0], name, link)
			if err != nil {
				return err
			}

			// Mejor esfuerzo, no bloqueante: sin esto, 'asterion plugin
			// build' de este mismo plugin fallaría después con
			// "replacement directory ../asterion-plugin-contract does
			// not exist" — dejarlo preparado ahora evita ese viaje en
			// falso. Si falla acá (sin red en este momento puntual, por
			// ejemplo), 'plugin build' lo va a reintentar solo más
			// tarde (ver internal/plugins.Build) — no vale la pena
			// hacer fallar un 'install' que ya terminó bien por esto.
			contractErr := plugins.EnsureContractRepo()

			if asJSON {
				printJSON(installed)
				return nil
			}
			if contractErr != nil {
				fmt.Printf("⚠ No pude preparar asterion-plugin-contract de una (%s) — 'asterion plugin build %s' lo va a reintentar.\n", contractErr, installed.Name)
			}
			verb := "instalado"
			if link {
				verb = "vinculado (sin copiar)"
			}
			fmt.Printf("✓ Plugin %q %s (%s)\n", installed.Name, verb, installed.Manifest.Version)
			if installed.Manifest.Description != "" {
				fmt.Println("  " + installed.Manifest.Description)
			}
			fmt.Println("  id local:", installed.ExternalRef)
			if link {
				fmt.Println("  carpeta:", installed.Dir)
			}
			if len(installed.Manifest.ConfigSchema) > 0 {
				fmt.Println("\nEste plugin necesita configuración antes de arrancar:")
				for _, f := range installed.Manifest.ConfigSchema {
					req := ""
					if f.Required {
						req = " (obligatorio)"
					}
					fmt.Printf("  - %s: %s%s\n", f.Key, f.Label, req)
				}
				fmt.Printf("\nConfigurala con: asterion plugin config set %s clave=valor\n", installed.Name)
				fmt.Printf("  (o sin argumentos, para un menú: asterion plugin config set %s)\n", installed.Name)
			}
			// Si el plugin declara servicios, la mayoría de esas claves no
			// hay que tipearlas: las completa 'plugin services up' después
			// de crear la base y el usuario. Decirlo acá evita que alguien
			// se ponga a buscar a mano una contraseña que Asterion genera.
			if svcs := installed.Manifest.Services; len(svcs) > 0 {
				names := make([]string, 0, len(svcs))
				for _, s := range svcs {
					names = append(names, fmt.Sprintf("%s (%s)", s.Name, s.Kind))
				}
				fmt.Printf("\nTambién necesita infraestructura externa: %s\n", strings.Join(names, ", "))
				fmt.Printf("Mira qué hay y qué falta con: asterion plugin services %s\n", installed.Name)
			}
			fmt.Printf("\nArrancalo con: asterion plugin start %s\n", installed.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Nombre a usar si no coincide con el que se puede derivar de la URL/plugin.yaml")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el registro instalado como JSON en vez de texto (lo usa backend-core)")
	cmd.Flags().BoolVar(&link, "link", false, "Registrar una carpeta local tal cual, sin clonar ni copiar — para plugins privados en desarrollo")
	return cmd
}

func pluginListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Lista los plugins instalados en esta máquina",
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := plugins.List()
			if err != nil {
				return err
			}
			printJSON(list)
			return nil
		},
	}
}

// pluginFindCmd es la versión legible-por-humano de 'plugin list' (que
// siempre imprime JSON, a propósito: es lo que consume backend-core para el
// dashboard). Sirve para revisar rápido en la terminal qué hay instalado
// antes de un 'plugin connect' — incluye cualquier plugin de esta máquina,
// propio o de terceros, publicado o instalado con --link para desarrollo
// privado: plugins.List() no distingue el origen, solo lee el estado local.
func pluginFindCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "find",
		Short: "Lista, en formato legible, los plugins instalados en esta máquina",
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := plugins.List()
			if err != nil {
				return err
			}
			if len(list) == 0 {
				fmt.Println("No hay ningún plugin instalado en esta máquina — 'asterion plugin install <repo-url>' para sumar uno.")
				return nil
			}
			printInstalledPlugins(list)
			return nil
		},
	}
}

func printInstalledPlugins(list []plugins.Installed) {
	for i, p := range list {
		desc := p.Manifest.Description
		if desc == "" {
			desc = "(sin descripción)"
		}
		fmt.Printf("%d) %s v%s — %s\n", i+1, p.Name, p.Manifest.Version, desc)
		fmt.Printf("   estado: %s", p.Status)
		if p.ConnectedProjectSlug != "" {
			fmt.Printf(" · conectado al proyecto %s de Asterion Cloud\n", p.ConnectedProjectSlug)
		} else {
			fmt.Println(" · no conectado a ningún proyecto de Asterion Cloud")
		}
	}
}

// resolveInstalledPlugin devuelve el plugin a usar: si ya se pasó un
// nombre, se respeta tal cual (plugins.Get valida que exista). Si no, se
// listan los plugins instalados en esta máquina para elegir uno por
// número o por nombre — mismo criterio que resolveProjectSlug en cloud.go
// para no obligar a memorizar el nombre exacto de antemano.
func resolveInstalledPlugin(name string) (plugins.Installed, error) {
	if name != "" {
		return plugins.Get(name)
	}

	list, err := plugins.List()
	if err != nil {
		return plugins.Installed{}, err
	}
	if len(list) == 0 {
		return plugins.Installed{}, fmt.Errorf("no hay ningún plugin instalado en esta máquina — 'asterion plugin install <repo-url>' primero")
	}

	fmt.Println("Elige qué plugin conectar:")
	printInstalledPlugins(list)
	fmt.Print("Número (o el nombre directamente): ")
	choice := trimNewline(readLine())
	if n, err := strconv.Atoi(choice); err == nil {
		if n >= 1 && n <= len(list) {
			return list[n-1], nil
		}
		return plugins.Installed{}, fmt.Errorf("no hay ningún plugin en la posición %d", n)
	}
	for _, p := range list {
		if p.Name == choice {
			return p, nil
		}
	}
	return plugins.Installed{}, fmt.Errorf("no encontré un plugin llamado %q", choice)
}

func pluginStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <name>",
		Short: "Estado real de un plugin (reconcilia contra si el proceso sigue vivo)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			installed, err := plugins.Status(args[0])
			if err != nil {
				return err
			}
			printJSON(installed)
			return nil
		},
	}
}

func pluginBuildCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "build <name>",
		Short: "Compila el binario (y el frontend, si tiene) de un plugin ya instalado",
		Long: "Paso explícito a propósito: Asterion nunca ejecuta código de un plugin de terceros por su\n" +
			"cuenta, ni siquiera para compilarlo — este comando es ese pedido puntual del operador, no algo\n" +
			"que 'install'/'start' disparen solos. Hoy sabe preparar plugins con language.name=\"go\" ('go\n" +
			"build') o \"python\" (crea/sincroniza el venv con 'pip install -r requirements.txt' — ver\n" +
			"Contract.language(..., venv=..., requirements=...) en Asterion Language para declarar\n" +
			"explícitamente dónde viven, si no siguen la convención de start.command) en su plugin.yaml —\n" +
			"si además tiene frontend/package.json, también corre 'pnpm install && pnpm build' ahí, sea\n" +
			"cual sea el lenguaje del backend.\n\n" +
			"Antes de compilar un plugin en Go, se asegura de que\n" +
			"~/.config/asterion/plugins/repos/asterion-plugin-contract esté clonada (o la repara si un\n" +
			"clone anterior quedó a medias) — todo plugin en Go la referencia con 'replace\n" +
			"../asterion-plugin-contract' en su propio go.mod, así que sin ella el build falla ahí mismo.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Printf("Compilando %q...\n", args[0])
			log, err := plugins.Build(args[0])
			if log != "" {
				fmt.Println(log)
			}
			if err != nil {
				return err
			}
			fmt.Printf("✓ Listo — 'asterion plugin start %s' ya debería funcionar\n", args[0])
			return nil
		},
	}
}

func pluginStartCmd() *cobra.Command {
	var asJSON bool
	var build bool
	cmd := &cobra.Command{
		Use:   "start <name>",
		Short: "Arranca el proceso del plugin en un puerto propio y espera a que responda health check",
		Long: "Sin --build (default), arranca el binario/dist QUE YA ESTABAN COMPILADOS — ver\n" +
			"'asterion plugin build'. Con --build, compila de nuevo (backend + frontend si\n" +
			"tiene) justo antes de arrancar, mismo criterio y mismo pedido explícito que\n" +
			"'plugin restart --build'.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if build {
				fmt.Printf("Compilando %q...\n", args[0])
				log, err := plugins.Build(args[0])
				if log != "" {
					fmt.Println(log)
				}
				if err != nil {
					return err
				}
			}
			installed, err := plugins.Start(args[0])
			if asJSON {
				printJSON(installed)
				return err
			}
			if err != nil {
				return err
			}
			fmt.Printf("✓ %q corriendo — puerto %d, pid %d\n", installed.Name, installed.Port, installed.PID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&build, "build", false, "Compilar de nuevo (backend + frontend) antes de arrancar — propaga cambios de código")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el estado resultante como JSON en vez de texto")
	return cmd
}

func pluginStopCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "stop <name>",
		Short: "Detiene el proceso del plugin",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			err := plugins.Stop(args[0])
			if err != nil {
				return err
			}
			if asJSON {
				installed, statusErr := plugins.Get(args[0])
				if statusErr != nil {
					return statusErr
				}
				printJSON(installed)
				return nil
			}
			fmt.Printf("✓ %q detenido\n", args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el estado resultante como JSON en vez de texto")
	return cmd
}

func pluginRestartCmd() *cobra.Command {
	var asJSON bool
	var build bool
	cmd := &cobra.Command{
		Use:   "restart <name>",
		Short: "Reinicia el proceso del plugin sin cambiarle el puerto",
		Long: "Para el proceso actual y lo vuelve a arrancar — a diferencia de encadenar\n" +
			"'plugin stop' + 'plugin start' a mano, espera a que el proceso viejo termine\n" +
			"de verdad antes de arrancar el nuevo, así el plugin recupera el mismo puerto\n" +
			"que tenía (siempre que nada más lo haya tomado mientras estaba parado) en vez\n" +
			"de que cada reinicio le asigne uno nuevo al azar.\n\n" +
			"Sin --build (default), reinicia el binario/dist QUE YA ESTABAN COMPILADOS —\n" +
			"si editaste el código (backend o frontend) desde la última vez que corriste\n" +
			"'plugin build', esos cambios NO se propagan solos. Con --build, compila de\n" +
			"nuevo (mismo paso que 'asterion plugin build', backend Go y frontend con\n" +
			"pnpm si el plugin tiene uno) justo antes de reiniciar — un solo comando para\n" +
			"el ciclo completo de desarrollo (editar código → build → restart) en vez de\n" +
			"encadenar 'plugin build' + 'plugin restart' a mano. Sigue siendo un pedido\n" +
			"explícito del operador cada vez (nunca implícito en un restart sin el flag) —\n" +
			"mismo criterio que 'plugin build': Asterion no recompila código de un plugin\n" +
			"sin que se lo pidan puntualmente.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if build {
				fmt.Printf("Compilando %q...\n", args[0])
				log, err := plugins.Build(args[0])
				if log != "" {
					fmt.Println(log)
				}
				if err != nil {
					return err
				}
			}
			installed, err := plugins.Restart(args[0])
			if asJSON {
				printJSON(installed)
				return err
			}
			if err != nil {
				return err
			}
			fmt.Printf("✓ %q reiniciado — puerto %d, pid %d\n", installed.Name, installed.Port, installed.PID)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el estado resultante como JSON en vez de texto")
	cmd.Flags().BoolVar(&build, "build", false, "Compilar de nuevo (backend + frontend) antes de reiniciar — propaga cambios de código")
	return cmd
}

func pluginRemoveCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Detiene (si está corriendo), borra el repo clonado y su configuración guardada",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := plugins.Uninstall(args[0]); err != nil {
				return err
			}
			if asJSON {
				printJSON(map[string]any{"removed": args[0]})
				return nil
			}
			fmt.Printf("✓ %q desinstalado\n", args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el resultado como JSON en vez de texto")
	return cmd
}

// pluginSetMainCmd marca un plugin como "principal": el que 'asterion
// local tunnel start' publica por default sin necesitar --port ni
// --plugin — ver internal/plugins.SetMain.
func pluginSetMainCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "set-main <name>",
		Short: "Marca un plugin como principal — el que se publica por default con 'local tunnel start'",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := plugins.SetMain(args[0]); err != nil {
				return err
			}
			if asJSON {
				installed, err := plugins.Get(args[0])
				if err != nil {
					return err
				}
				printJSON(installed)
				return nil
			}
			fmt.Printf("✓ %q marcado como plugin principal\n", args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el registro resultante como JSON en vez de texto")
	return cmd
}

func pluginUnsetMainCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "unset-main",
		Short: "Quita la marca de principal (si había alguno) — nadie queda como principal",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := plugins.UnsetMain(); err != nil {
				return err
			}
			if asJSON {
				printJSON(map[string]any{"unset": true})
				return nil
			}
			fmt.Println("✓ Ya no hay ningún plugin marcado como principal")
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el resultado como JSON en vez de texto")
	return cmd
}

// pluginSetServiceCmd agrupa esta instalación bajo un nombre de servicio
// lógico — distinto de 'connect' (que vincula a un PROYECTO de Cloud):
// esto vincula a un SERVICIO, para que el heartbeat lo reporte al
// Service Registry y Cloud pueda contar cuántas réplicas de ese mismo
// servicio existen entre instancias (ver internal/plugins.SetServiceName
// y reportHeartbeat en agent.go). No exclusivo como set-main: dos
// plugins distintos pueden pertenecer a dos servicios distintos (o al
// mismo) sin pisarse.
func pluginSetServiceCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "set-service <name> <service-name>",
		Short: "Agrupa esta instalación bajo un nombre de servicio (para el Service Registry de Cloud)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := plugins.SetServiceName(args[0], args[1]); err != nil {
				return err
			}
			if asJSON {
				installed, err := plugins.Get(args[0])
				if err != nil {
					return err
				}
				printJSON(installed)
				return nil
			}
			fmt.Printf("✓ %q ahora forma parte del servicio %q\n", args[0], args[1])
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el registro resultante como JSON en vez de texto")
	return cmd
}

func pluginUnsetServiceCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "unset-service <name>",
		Short: "Saca esta instalación de cualquier servicio al que perteneciera",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := plugins.UnsetServiceName(args[0]); err != nil {
				return err
			}
			if asJSON {
				printJSON(map[string]any{"unset": true})
				return nil
			}
			fmt.Printf("✓ %q ya no pertenece a ningún servicio\n", args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el resultado como JSON en vez de texto")
	return cmd
}

func pluginConfigCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "config",
		Short: "Configuración de un plugin (se guarda cifrada en esta máquina, nunca en el cliente)",
	}
	root.AddCommand(pluginConfigSetCmd(), pluginConfigShowCmd(), pluginConfigExportCmd(), pluginConfigImportCmd())
	return root
}

func pluginConfigImportCmd() *cobra.Command {
	var file string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "import <name> --file <archivo.env>",
		Short: "Importa un .env al config cifrado del plugin (sin mostrar valores)",
		Long: "Lee un archivo .env y copia solo las claves declaradas en el config_schema del\n" +
			"plugin. Acepta MYSQL_HOST o ASTERION_PLUGIN_CONFIG_MYSQL_HOST. No imprime\n" +
			"valores ni secretos; solo las claves importadas/ignoradas.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if file == "" {
				return fmt.Errorf("falta --file <archivo.env>")
			}
			result, err := plugins.ImportEnv(args[0], file)
			if err != nil {
				return err
			}
			if asJSON {
				printJSON(result)
				return nil
			}
			fmt.Printf("✓ %d clave(s) importadas al config de %s\n", len(result.Imported), args[0])
			for _, key := range result.Imported {
				fmt.Println("  -", key)
			}
			if len(result.Skipped) > 0 {
				fmt.Printf("  %d clave(s) ignoradas (no están en config_schema o son de identidad)\n", len(result.Skipped))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "Archivo .env a importar")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Salida JSON sin valores")
	return cmd
}

func pluginConfigExportCmd() *cobra.Command {
	var out string
	var force bool
	cmd := &cobra.Command{
		Use:   "export <name>",
		Short: "Exporta la configuración completa a un .env 600 (runtime + fallbacks standalone)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := plugins.ExportEnv(args[0], out, force)
			if err != nil {
				return err
			}
			fmt.Printf("✓ Configuración exportada a %s (600)\n", path)
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "Archivo de salida (default <plugin>/.asterion/env)")
	cmd.Flags().BoolVar(&force, "force", false, "Reemplaza el archivo si ya existe")
	return cmd
}

func pluginConfigSetCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "set <name> [clave=valor ...]",
		Short: "Guarda uno o más valores de configuración, cifrados — sin pares clave=valor abre un menú interactivo",
		Long: "Con pares clave=valor guarda directo (lo que sirve para scripts y CI).\n\n" +
			"SIN pares abre un menú interactivo con los campos que el plugin declara en su\n" +
			"config_schema, numerados y con su estado (✓ ya configurado, ✗ obligatorio que\n" +
			"falta, · opcional): se elige uno por número, o 'f' para completar de corrido\n" +
			"solo los obligatorios que faltan. Los campos marcados 'secret' se piden sin\n" +
			"eco en la terminal. Al guardar, imprime el comando no interactivo equivalente\n" +
			"— con los secretos como <clave>, nunca su valor — para poder repetir la misma\n" +
			"config en otra máquina o dejarla documentada.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if len(args) == 1 {
				if asJSON {
					return fmt.Errorf("--json no aplica al menú interactivo — pasa los pares clave=valor")
				}
				return runConfigWizard(name)
			}
			values := make(map[string]string, len(args)-1)
			for _, kv := range args[1:] {
				parts := strings.SplitN(kv, "=", 2)
				if len(parts) != 2 || parts[0] == "" {
					return fmt.Errorf("formato inválido %q — usa clave=valor", kv)
				}
				values[parts[0]] = parts[1]
			}
			if err := plugins.SetConfig(name, values); err != nil {
				return err
			}
			if asJSON {
				printJSON(map[string]any{"updated": name, "fields": len(values)})
				return nil
			}
			fmt.Printf("✓ Config de %q actualizada (%d campo(s))\n", name, len(values))
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el resultado como JSON en vez de texto")
	return cmd
}

func pluginConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Muestra la config guardada (los campos marcados 'secret' en plugin.yaml salen enmascarados)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			installed, err := plugins.Get(args[0])
			if err != nil {
				return err
			}
			masked, err := plugins.GetConfigMasked(installed)
			if err != nil {
				return err
			}
			printJSON(masked)
			return nil
		},
	}
}

// connectResult es el resultado de conectar UN plugin instalado a un
// proyecto — una fila del reporte que arma --all. Vive acá (no en
// internal/plugins) porque conectar de por sí ya cruza dos paquetes
// (plugins.Save + apiclient.Client.ConnectLocalPlugin), igual que ya
// hacía el código de un solo plugin antes de esto.
type connectResult struct {
	Installed        plugins.Installed `json:"installed"`
	AlreadyConnected bool              `json:"already_connected"`
	Error            string            `json:"error,omitempty"`
}

func connectOne(client *apiclient.Client, projectSlug string, installed plugins.Installed) connectResult {
	result, err := client.ConnectLocalPlugin(projectSlug, map[string]any{
		"external_ref": installed.ExternalRef,
		"name":         installed.Name,
		"version":      installed.Manifest.Version,
		"source_repo":  installed.Manifest.Repo,
	})
	if err != nil {
		return connectResult{Installed: installed, Error: err.Error()}
	}

	already, _ := result["already_connected"].(bool)
	installed.ConnectedProjectSlug = projectSlug
	if err := plugins.Save(installed); err != nil {
		return connectResult{Installed: installed, Error: err.Error()}
	}
	return connectResult{Installed: installed, AlreadyConnected: already}
}

func printConnectResult(r connectResult) {
	if r.Error != "" {
		fmt.Printf("✗ %s — %s\n", r.Installed.Name, r.Error)
		return
	}
	if r.AlreadyConnected {
		fmt.Printf("✓ %s — ya estaba conectado (se reusó el mismo registro, no se duplicó)\n", r.Installed.Name)
	} else {
		fmt.Printf("✓ %s — conectado\n", r.Installed.Name)
	}
}

// pluginConnectCmd vincula un plugin instalado localmente a un proyecto de
// Asterion Cloud — mismo mecanismo que cloudConnectCmd para instancias
// (ver cloud.go:connectLocalInstance): external_ref como identidad
// estable, reusa la fila si ya estaba conectado en vez de duplicarla.
// Tanto <name> como --project son opcionales: sin ellos, el comando lista
// los plugins instalados y los proyectos disponibles para elegir
// interactivamente (mismo criterio que 'asterion cloud connect'). Con
// --all, conecta TODOS los plugins instalados al mismo proyecto (resuelto
// una sola vez, antes de recorrerlos) — un plugin que falla no corta el
// resto, mismo criterio que 'plugin update --all'.
func pluginConnectCmd() *cobra.Command {
	var projectSlug string
	var asJSON bool
	var all bool
	cmd := &cobra.Command{
		Use:   "connect [name]",
		Short: "Vincula uno (o, con --all, todos) los plugins instalados localmente a un proyecto de Asterion Cloud",
		Long: "No duplica el plugin del lado de Cloud si ya estaba conectado: la identidad\n" +
			"real es el id local (external_ref) generado al instalarlo — Local y Cloud son\n" +
			"dos formas de ver el mismo plugin, nunca dos filas distintas.\n\n" +
			"Si se omite [name] (y no se pasa --all), lista los plugins instalados en esta\n" +
			"máquina para elegir uno (igual que 'asterion plugin find'). Si se omite\n" +
			"--project, lista tus proyectos de Asterion Cloud para elegir uno, u ofrece crear\n" +
			"uno nuevo si todavía no tienes ninguno — con --all, ese proyecto se resuelve una\n" +
			"sola vez y se usa para todos.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			if all && name != "" {
				return fmt.Errorf("pasa un nombre o --all, no los dos")
			}

			client, err := newAPIClient()
			if err != nil {
				return err
			}

			if all {
				list, err := plugins.List()
				if err != nil {
					return err
				}
				if len(list) == 0 {
					return fmt.Errorf("no hay ningún plugin instalado en esta máquina — 'asterion plugin install <repo-url>' primero")
				}
				resolvedProjectSlug, err := resolveProjectSlug(client, projectSlug)
				if err != nil {
					return err
				}
				results := make([]connectResult, 0, len(list))
				for _, installed := range list {
					results = append(results, connectOne(client, resolvedProjectSlug, installed))
				}
				if asJSON {
					printJSON(map[string]any{"project": resolvedProjectSlug, "results": results})
					return nil
				}
				fmt.Printf("Proyecto: %s\n\n", resolvedProjectSlug)
				anyErr := false
				for _, r := range results {
					printConnectResult(r)
					if r.Error != "" {
						anyErr = true
					}
				}
				if anyErr {
					return fmt.Errorf("algún plugin no se pudo conectar — ver el detalle arriba")
				}
				return nil
			}

			installed, err := resolveInstalledPlugin(name)
			if err != nil {
				return err
			}
			resolvedProjectSlug, err := resolveProjectSlug(client, projectSlug)
			if err != nil {
				return err
			}
			result := connectOne(client, resolvedProjectSlug, installed)

			if asJSON {
				printJSON(result)
				if result.Error != "" {
					return fmt.Errorf("%s", result.Error)
				}
				return nil
			}
			if result.Error != "" {
				return fmt.Errorf("%s", result.Error)
			}
			if result.AlreadyConnected {
				fmt.Println("✓ Ya estaba conectado a Asterion Cloud (se reusó el mismo registro, no se duplicó)")
			} else {
				fmt.Println("✓ Plugin conectado a Asterion Cloud")
			}
			fmt.Printf("\nPlugin:\n  %s (id local %s)\n\nCloud:\n  proyecto %s\n", installed.Name, installed.ExternalRef, resolvedProjectSlug)
			return nil
		},
	}
	cmd.Flags().StringVar(&projectSlug, "project", "", "Proyecto de Asterion Cloud (opcional — si se omite, se elige interactivamente)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el resultado como JSON en vez de texto")
	cmd.Flags().BoolVar(&all, "all", false, "Conectar todos los plugins instalados al mismo proyecto")
	return cmd
}

// pluginDisconnectCmd es lo que hace falta para poder reconectar un plugin
// a OTRO proyecto: mientras siga 'connected', connect_local_plugin del
// backend rechaza con 409 cualquier intento de conectarlo a un proyecto
// distinto (chequeo real por status, no solo de nombre — el backend tenía
// un bug real acá, corregido junto con esto: un plugin desconectado
// seguía bloqueando para siempre la reconexión a otro proyecto porque la
// fila nunca perdía su project_id viejo). A diferencia de
// 'cloud disconnect' (instancias), acá --project es opcional: el propio
// 'plugin connect' ya guarda a qué proyecto quedó conectado cada plugin en
// state.json, así que por default se usa ese.
func pluginDisconnectCmd() *cobra.Command {
	var projectSlug string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "disconnect <name>",
		Short: "Desconecta un plugin de su proyecto de Asterion Cloud (libre para reconectarlo a otro)",
		Long: "El backend no borra el registro, lo marca 'disconnected' (para no perder el\n" +
			"historial) — pero eso alcanza para que 'asterion plugin connect' pueda volver a\n" +
			"conectarlo, al mismo proyecto o a uno distinto. No toca nada de la instalación\n" +
			"local (para eso está 'asterion plugin remove').",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			installed, err := plugins.Get(args[0])
			if err != nil {
				return err
			}

			resolvedProjectSlug := projectSlug
			if resolvedProjectSlug == "" {
				resolvedProjectSlug = installed.ConnectedProjectSlug
			}
			if resolvedProjectSlug == "" {
				return fmt.Errorf("no sé a qué proyecto está conectado %q — pasa --project", installed.Name)
			}

			cfg, email, err := requireSessionEmail()
			if err != nil {
				return err
			}
			if err := confirmByEmailCode(cfg, email, fmt.Sprintf("desconectar %q del proyecto %q", installed.Name, resolvedProjectSlug)); err != nil {
				return err
			}

			client, err := newAPIClient()
			if err != nil {
				return err
			}

			// connect-local es idempotente: resuelve el id remoto del plugin
			// en ese proyecto sin duplicar nada — es la única forma de saber
			// qué desconectar del lado de Cloud. Si en realidad está
			// conectado a OTRO proyecto, esto mismo lo va a decir con el 409
			// de siempre.
			result, err := client.ConnectLocalPlugin(resolvedProjectSlug, map[string]any{
				"external_ref": installed.ExternalRef,
				"name":         installed.Name,
				"version":      installed.Manifest.Version,
				"source_repo":  installed.Manifest.Repo,
			})
			if err != nil {
				return fmt.Errorf("no encontré la conexión a Cloud de %q en el proyecto %q: %w", installed.Name, resolvedProjectSlug, err)
			}
			pluginMap, _ := result["plugin"].(map[string]any)
			idFloat, _ := pluginMap["id"].(float64)

			if err := client.DisconnectPlugin(resolvedProjectSlug, int(idFloat)); err != nil {
				return err
			}

			installed.ConnectedProjectSlug = ""
			if err := plugins.Save(installed); err != nil {
				return err
			}

			if asJSON {
				printJSON(map[string]any{"disconnected": installed.Name, "project": resolvedProjectSlug})
				return nil
			}
			fmt.Printf("✓ %q desconectado del proyecto %q — libre para reconectarlo al mismo proyecto o a otro\n", installed.Name, resolvedProjectSlug)
			return nil
		},
	}
	cmd.Flags().StringVar(&projectSlug, "project", "", "Proyecto de Asterion Cloud (opcional — por default el que ya tenía guardado en 'plugin connect')")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Imprimir el resultado como JSON en vez de texto")
	return cmd
}

// pluginCallAction es lo que corre 'asterion plugin <nombre> <instrucción>'
// (fallback del root cuando <nombre> no matchea ningún subcomando fijo):
// resuelve la action declarada en el plugin.yaml, arma la URL real contra
// el puerto del plugin (127.0.0.1, mismo destino que ya usa el reverse
// proxy del dashboard) y la invoca de verdad — nunca pasa por
// backend-core, el CLI no lo necesita para pegarle a localhost.
func pluginCallAction(args []string, dataFlag string, paramFlags []string) error {
	if len(args) == 0 {
		return fmt.Errorf("uso: asterion plugin <nombre> <instrucción> (ver 'asterion plugin --help')")
	}

	name := args[0]
	installed, err := plugins.Get(name)
	if err != nil {
		return fmt.Errorf("%q no es ni un subcomando de 'asterion plugin' ni un plugin instalado (ver 'asterion plugin list')", name)
	}

	if len(args) == 1 {
		if len(installed.Manifest.Actions) == 0 {
			return fmt.Errorf("%q no declara ninguna action en su plugin.yaml", name)
		}
		fmt.Printf("Instrucciones disponibles para %q:\n", name)
		for _, a := range installed.Manifest.Actions {
			desc := a.Description
			if desc != "" {
				desc = " — " + desc
			}
			fmt.Printf("  %s (%s %s)%s\n", a.Name, a.Method, a.Endpoint, desc)
		}
		return nil
	}

	instruction := args[1]
	var action *plugins.ActionSpec
	for i := range installed.Manifest.Actions {
		if installed.Manifest.Actions[i].Name == instruction {
			action = &installed.Manifest.Actions[i]
			break
		}
	}
	if action == nil {
		names := make([]string, len(installed.Manifest.Actions))
		for i, a := range installed.Manifest.Actions {
			names[i] = a.Name
		}
		return fmt.Errorf("%q no declara ninguna instrucción llamada %q — disponibles: %s", name, instruction, strings.Join(names, ", "))
	}

	if installed.Status != "running" {
		return fmt.Errorf("%q no está corriendo (asterion plugin start %s)", name, name)
	}

	endpoint := action.Endpoint
	for _, kv := range paramFlags {
		key, value, ok := strings.Cut(kv, "=")
		if !ok {
			return fmt.Errorf("--param inválido %q — se espera clave=valor", kv)
		}
		endpoint = strings.ReplaceAll(endpoint, "{"+key+"}", value)
	}

	basePath := ""
	if installed.Manifest.API != nil {
		basePath = installed.Manifest.API.BasePath
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s%s", installed.Port, basePath, endpoint)

	var body io.Reader
	if dataFlag != "" {
		body = strings.NewReader(dataFlag)
	}
	req, err := http.NewRequest(action.Method, url, body)
	if err != nil {
		return err
	}
	if dataFlag != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("no se pudo conectar con %q en el puerto %d: %w", name, installed.Port, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		fmt.Fprintf(os.Stderr, "%q respondió %d\n", name, resp.StatusCode)
	}

	var parsed any
	if json.Unmarshal(respBody, &parsed) == nil {
		printJSON(parsed)
	} else {
		fmt.Println(string(bytes.TrimSpace(respBody)))
	}
	return nil
}
