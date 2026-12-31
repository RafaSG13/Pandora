# Instalación

**Homebrew** (probado en macOS; la fórmula también tiene entradas para Linux):

```sh
brew install RafaSG13/tap/pandora
```

**Scoop** (Windows, desde la 1.2.0):

```powershell
scoop bucket add pandora https://github.com/RafaSG13/scoop-bucket
scoop install pandora
```

**Debian, Ubuntu, Fedora y derivadas** (desde la 1.2.0). Descarga el `.deb` o el `.rpm` para tu CPU (`amd64` o `arm64`) desde la [página de Releases](https://github.com/RafaSG13/Pandora/releases) e instala el archivo:

```sh
sudo apt install ./pandora_<version>_linux_<arch>.deb   # Debian, Ubuntu
sudo dnf install ./pandora_<version>_linux_<arch>.rpm   # Fedora, RHEL
```

Los paquetes incluyen las páginas de manual y el enlace `pandora-askpass`. No hay repositorio de apt ni de dnf, así que el sistema no actualiza Pandora: instala el paquete nuevo encima del anterior. Los paquetes no están firmados; compruébalos igual que los archivos de más abajo.

**GitHub Actions y contenedores** (desde la 1.2.0): la acción `setup-pandora` y la imagen `ghcr.io/rafasg13/pandora`; consulta [Use a vault in CI](../guides/scripting-and-ci.md#use-a-vault-in-ci) (en inglés).

**Binario precompilado.** Descarga el archivo para tu sistema operativo y tu CPU desde la [página de Releases](https://github.com/RafaSG13/Pandora/releases), compáralo con `checksums.txt` y pon `pandora` en tu `PATH`:

```sh
shasum -a 256 -c checksums.txt --ignore-missing
tar -xzf pandora_<version>_<os>_<arch>.tar.gz
install -m 0755 pandora /usr/local/bin/pandora
```

Cada archivo y paquete de release incluye además una atestación firmada de procedencia de la compilación, generada por el flujo de trabajo de release en GitHub. Con la [GitHub CLI](https://cli.github.com) puedes comprobar que el archivo que descargaste se compiló con el flujo de trabajo de este repositorio:

```sh
gh attestation verify pandora_<version>_<os>_<arch>.tar.gz --repo RafaSG13/Pandora
```

`checksums.txt` por sí solo prueba menos, porque se descarga del mismo sitio que el archivo. Los binarios siguen sin estar firmados por Apple ni Microsoft ni notarizados. En macOS, Gatekeeper puede bloquear un binario descargado: ejecuta `xattr -d com.apple.quarantine pandora` una vez, o compila desde el código fuente.

**Con Go** (la versión indicada en la directiva `go` de [`go.mod`](https://github.com/RafaSG13/Pandora/blob/main/go.mod)):

```sh
go install github.com/RafaSG13/Pandora/cmd/pandora@latest
```

**Desde un clon del repositorio:**

```sh
git clone https://github.com/RafaSG13/Pandora.git
cd Pandora
make build          # builds bin/pandora with the version embedded
```

Comprueba la instalación con `pandora --version`.

### Requisitos de la plataforma

Pandora guarda todo en su propio archivo de bóveda cifrado y no necesita ningún almacén de secretos del sistema, así que también funciona sin interfaz gráfica (servidores, contenedores, WSL, CI). Copiar al portapapeles requiere:

| Plataforma | Portapapeles                                |
| ---------- | ------------------------------------------- |
| macOS      | `pbcopy` / `pbpaste` (integrados)           |
| Windows    | integrado                                   |
| Linux      | `wl-clipboard` (Wayland; necesario para ocultar la copia), `xclip` o `xsel` (X11) |
| WSL        | `clip.exe` y `powershell.exe` (integrados)  |

## Actualizar desde la 0.7 {#upgrading-from-07}

Pandora 0.8 guarda los valores en el archivo de la bóveda en lugar de en el llavero del sistema operativo y no puede leer datos de la 0.7 ni de versiones anteriores. No hay migración automática: con datos antiguos, todos los comandos y la interfaz se detienen con este mensaje y no cambian nada:

```text
the vault was made by Pandora 0.7 or earlier, which this version cannot read (nothing was changed). To keep your secrets: run 'pandora export --values -o FILE' with Pandora 0.7, move <config dir>/vault.json and the vault.json.bak, audit.log and metadata.json in <config dir> (those that exist) out of the way, then run 'pandora import --values FILE' with this version
```

1. **Antes de actualizar**, con la 0.7, exporta todo (te pide la contraseña maestra y después una frase de contraseña dos veces) y comprueba el archivo:

    ```sh
    pandora export --values -o backup.age
    pandora import --values --dry-run backup.age
    ```

2. Actualiza: `brew upgrade pandora` (o instala el nuevo binario).
3. Mueve los archivos antiguos fuera de la carpeta de configuración (`~/Library/Application Support/pandora` en macOS, `$XDG_CONFIG_HOME/pandora` o `~/.config/pandora` en Linux, `%AppData%\pandora` en Windows): `vault.json`, `vault.json.bak`, `audit.log` (y `audit.log.1`), `metadata.json`, los que existan. `config.json` puede quedarse.
4. Importa con la 0.8. Esto crea la bóveda nueva: elige una contraseña maestra y después introduce la frase de contraseña de la exportación.

    ```sh
    pandora import --values backup.age
    ```

5. Cuando hayas comprobado los secretos, borra `backup.age` de forma segura.

Lo que no se traspasa:

- El historial de valores.
- La identidad para compartir y los pares de confianza: `pandora id` muestra una clave nueva; vuelve a añadir a tus pares, y ellos deben volver a añadirte a ti.
- El registro de auditoría antiguo. Está sellado con la clave de datos antigua; conserva el archivo movido solo si quieres leerlo con la 0.7.

**Entradas antiguas del llavero.** La 0.8 deja intactas las entradas antiguas (servicio `pandora-cli`, una por cada fragmento de valor). Bórralas cuando hayas comprobado la importación:

- macOS: Acceso a Llaveros, busca `pandora-cli`, o repite `security delete-generic-password -s pandora-cli` hasta que falle.
- Linux: `secret-tool clear service pandora-cli`.
- Windows: las entradas del Administrador de credenciales cuyo nombre empiece por `pandora-cli` (`cmdkey /list`).

**Volver atrás.** Homebrew conserva solo la última fórmula, así que tras `brew upgrade` la vía de vuelta es el archivo de la 0.7.0 de la [página de Releases](https://github.com/RafaSG13/Pandora/releases). Los archivos de bóveda antiguos que moviste siguen funcionando con ella, junto con las entradas del llavero si no las has borrado.
