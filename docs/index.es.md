---
title: Pandora
hide:
  - navigation
  - toc
---

<div class="pd-landing" markdown>

<div class="pd-hero" markdown>
<div class="pd-banner"><img src="assets/pandora-logo.svg" alt="Pandora"></div>

# Una bóveda de terminal para secretos de desarrollo, sin nube de por medio.

!!! note "Documentación en español"
    Este sitio está disponible en español en las páginas orientadas al usuario. Las páginas de seguridad, la promesa de estabilidad y la referencia de opciones generada siguen en inglés, que es la fuente de verdad. Las páginas sin traducir se muestran en inglés.

Pandora guarda claves de API, tokens, contraseñas y claves privadas en un único archivo de bóveda cifrado, protegido por una contraseña maestra. Tiene una interfaz de terminal rápida y una línea de comandos automatizable. Un único binario estático, sin cuenta, sin red, sin telemetría.

<a class="pd-btn fill" href="getting-started/installation/">Instalar</a>
<a class="pd-btn line" href="security/threat-model/">Lee el modelo de amenazas</a>
<a class="pd-btn line" href="https://github.com/RafaSG13/Pandora">GitHub</a>
</div>

## Por qué Pandora

<div class="pd-grid" markdown>
<div class="pd-card" style="--c: var(--pd-purple)" markdown>
### Cifrado y local
Los nombres, las notas y los valores se cifran con Argon2id y XChaCha20-Poly1305, y cada secreto se sella por separado en un único archivo de bóveda en tu equipo.
</div>
<div class="pd-card" style="--c: var(--pd-gold)" markdown>
### Pensado para el shell
`pandora run -- cmd` inyecta un secreto en un único proceso. `get`, `add`, `env`, `export` e `import` lo hacen automatizable, con códigos de salida estables para CI.
</div>
<div class="pd-card" style="--c: var(--pd-cyan)" markdown>
### Seguro por defecto
Los valores están ocultos hasta que los muestras, el portapapeles se borra a los 15 segundos y se oculta del historial del portapapeles en macOS y Windows, y la pantalla se bloquea sola por inactividad.
</div>
<div class="pd-card" style="--c: var(--pd-green)" markdown>
### Comparte sin servidor
Envía los secretos que elijas a otra máquina como un archivo, firmado por ti y cifrado para el destinatario con una clave híbrida poscuántica. Sin frase de contraseña, sin red.
</div>
<div class="pd-card" style="--c: var(--pd-magenta)" markdown>
### Rápido para encontrar cosas
Búsqueda difusa con los calificadores `tag:`, `cat:` y `user:`, selectores de categoría y etiqueta, avisos de caducidad y un historial de valores al que puedes volver atrás.
</div>
<div class="pd-card" style="--c: var(--pd-red)" markdown>
### Honesto sobre sus límites
El [modelo de amenazas](security/threat-model.md) explica lo que no cubre: malware que se ejecuta como tú, gestores de portapapeles que ignoran la marca de ocultación y contraseñas maestras perdidas.
</div>
</div>

## Míralo en acción

<div class="pd-demo" markdown>
<img src="assets/demo.gif" alt="The terminal interface: browsing, revealing, filtering, adding a secret">

La interfaz de terminal: explora, muestra, filtra por etiqueta y añade un secreto con el generador.
</div>

<div class="pd-demo" markdown>
<img src="assets/demo-cli.gif" alt="The command line: run, id, peer add, export --to, import">

La línea de comandos: inyecta un secreto en un comando y luego compártelo con otra máquina.
</div>

<div class="pd-shots" markdown>
<figure><img src="assets/screenshots/browse.png" alt="Browse mode"><figcaption>Explorar</figcaption></figure>
<figure><img src="assets/screenshots/reveal.png" alt="A revealed value"><figcaption>Mostrar</figcaption></figure>
<figure><img src="assets/screenshots/picker.png" alt="Category and tag picker"><figcaption>Selector de filtros</figcaption></figure>
<figure><img src="assets/screenshots/compact.png" alt="Compact rows"><figcaption>Filas compactas</figcaption></figure>
<figure><img src="assets/screenshots/form.png" alt="New secret form"><figcaption>Nuevo secreto</figcaption></figure>
<figure><img src="assets/screenshots/help.png" alt="Help overlay"><figcaption>Ayuda</figcaption></figure>
</div>

## Primeros pasos

```sh
brew install RafaSG13/tap/pandora   # o: go install github.com/RafaSG13/Pandora/cmd/pandora@latest
pandora
```

## Encuentra tu camino

<div class="pd-grid" markdown>
<div class="pd-card" style="--c: var(--pd-purple)" markdown>
### [Primeros pasos](getting-started/installation.md)
Instala, verifica una descarga y da los primeros pasos.
</div>
<div class="pd-card" style="--c: var(--pd-gold)" markdown>
### [Seguridad](security/threat-model.md)
Modelo de amenazas, criptografía, formato de la bóveda, compartición y Uso seguro de Pandora.
</div>
<div class="pd-card" style="--c: var(--pd-cyan)" markdown>
### [Guías](guides/scripting-and-ci.md)
Automatización y CI, copias de seguridad y recuperación, importación, historial y auditoría.
</div>
<div class="pd-card" style="--c: var(--pd-green)" markdown>
### [Referencia](reference/cli.md)
Cada comando y opción, el archivo de configuración y los atajos de teclado.
</div>
</div>

!!! note "Estable desde la 1.0"
    La línea de comandos, la salida JSON y los formatos de bóveda, exportación y compartición solo cambian por adición en las versiones menores: consulta la [promesa de estabilidad](STABILITY.md).

Para informar de una vulnerabilidad, sigue la [política de seguridad](https://github.com/RafaSG13/Pandora/blob/main/SECURITY.md).

</div>
