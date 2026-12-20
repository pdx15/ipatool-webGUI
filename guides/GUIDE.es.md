# 🖥️ ipatool GUI – Guía de uso (Español)

🌍 Otros idiomas: [índice de guías](README.md)

La interfaz gráfica (GUI) de **ipatool** permite buscar, licenciar y descargar paquetes `.ipa` de la App Store de Apple sin usar la línea de comandos, y también instalarlos en un iPhone, iPad o Apple TV.

---

## 🚀 Inicio en un clic

1. **Descomprime el archivo** en cualquier carpeta.
2. **Haz doble clic en `ipatool-gui.bat`** (o en `ipatool.exe`).
3. La interfaz se abre en el navegador.

## 🍎🐧 Ejecución en macOS y Linux

El archivo ya incluye todo lo que el programa necesita: las herramientas de Apple, `usbmuxd` y sus bibliotecas. No hace falta Homebrew ni paquetes de la distribución.

1. **Descarga el archivo de tu sistema:** `…-arm64-macOS.tar.gz`, `…-amd64-macOS.tar.gz`, `…-amd64-linux.tar.gz` (x86_64) o `…-arm64-linux.tar.gz` (ARM: Raspberry Pi, servidores ARM, máquinas virtuales ARM).
2. **Descomprímelo y ejecuta desde dentro de la carpeta:** `./ipatool-gui.sh` — el programa busca `tools/` a su lado.
3. **macOS:** quita una vez el atributo de cuarentena: `xattr -dr com.apple.quarantine .`
4. **Linux:** en el primer inicio pulsa **«Habilitar acceso USB»** — el programa pide la contraseña del administrador una vez, instala la regla udev y arranca el `usbmuxd` incluido. Sin esto el equipo no ve ningún iPhone por cable: es lo único que no puede ir dentro del archivo, porque escribe en `/etc`.

> La compilación para Linux necesita glibc 2.31 o superior: Debian 11, Ubuntu 20.04, RHEL 9, Fedora y todo lo más reciente, también en ARM.

---

## 1. Cuenta de Apple ID

- Introduce el correo y la contraseña; el código de seis dígitos de la verificación en dos pasos se pide en una ventana aparte.
- La frase de paso del llavero local la genera la propia GUI: no hace falta abrir una terminal, y no es la contraseña de tu Apple ID.
- Tras iniciar sesión se carga el historial de compras de la cuenta y la sesión se conserva para la próxima vez.

## 2. Buscar apps

- En el buscador: nombre, Bundle ID o un enlace de la App Store (`https://apps.apple.com/app/id…`).
- Filtros para iPhone, iPad y Apple TV.
- Cada fila muestra icono, precio, versión y Bundle ID, y ofrece **Descargar**, obtener la licencia y **Versiones**.
- Además de las apps actuales aparece el catálogo incluido de aplicaciones retiradas de la App Store.

## 3. Descarga directa

- Escribe el Bundle ID o el App ID numérico y empieza la descarga.
- Puedes indicar un ID de versión concreto para bajar una compilación antigua.
- El paquete se guarda en la carpeta de la biblioteca, que se muestra en el campo; la licencia se obtiene automáticamente.
- Si no escribes un nombre, el archivo se llama como la app, la versión, la versión mínima de iOS y la parte del Apple ID antes de `@`, por ejemplo `Pinterest_14.39_iOS16.0_spdx15.ipa`.

## 4. Descarga masiva

- Pega una lista o elige un archivo `.txt`: cada línea lleva el nombre y el App ID numérico (`1Password 7: 568903335`); también se entienden los enlaces de la App Store.
- Indica la plataforma y si se obtiene la licencia automáticamente, y pulsa **Comprobar con Apple ID**: cada ID pasa por la descarga directa, así que el resultado dice qué se puede descargar de verdad. Los paquetes se guardan en la carpeta de la biblioteca que aparece en el campo; se cambia en la pestaña «Biblioteca».
- Las apps que esta cuenta no posee aparecen aparte como filtradas; el resto se marca y se descarga con **Descargar seleccionadas**, por la misma cola.
- Una app que no responde más tiempo del configurado se marca como bloqueada y se puede reintentar; la lista se guarda en un `.txt`.

## 5. Historial de versiones

- Escribe el Bundle ID o el App ID y pide las versiones.
- La lista muestra todas las compilaciones publicadas con su fecha.
- Cada fila se descarga por separado, con la misma cola de descargas.

## 6. Historial de compras

- Todas las apps del Apple ID activo con su Bundle ID, App ID y fecha de compra; la lista se carga al iniciar sesión y se refresca con **Actualizar**.
- Filtro por sistema y la opción **Solo ocultas** con contador: las apps ocultas de la tienda suelen encontrarse solo aquí.
- Cada fila ofrece **Descargar** y **Versiones**.
- La lista se guarda en un `.txt` y sirve directamente como entrada de la descarga masiva.

## 7. Gestor de descargas

- Porcentaje, velocidad y estado en vivo durante la descarga.
- Un botón abre la carpeta con el `.ipa` ya descargado.

## 8. Cola de descargas con pausa y reanudación

- Toda descarga —una app, una versión antigua o un elemento de un volcado masivo— entra en una sola cola y muestra su puesto.
- Por archivo: **Pausar**, **Reanudar**, **Cancelar** y ↑/↓ para reordenar los que esperan, además de **Pausar todo** y **Reanudar todo**.
- La pausa no borra lo descargado: ipatool escribe en `<nombre>.ipa.tmp` y continúa con una petición por rangos desde el último byte.
- Por defecto se descarga un archivo a la vez, porque Apple limita las transferencias paralelas.

## 9. Biblioteca de IPA

- Pestaña propia con todos los `.ipa` y `.pkg` de la carpeta de descargas: nombre, versión, sistema mínimo, tamaño y fecha leídos del propio paquete.
- La **cuenta** del paquete sale de la `iTunesMetadata.plist` dentro del `.ipa`, así que sigue siendo correcta tras renombrar; se muestra como 👤.
- Orden por nombre, fecha, tamaño o versión, con la dirección en ↑/↓.
- Filtros por **cuenta** y por **sistema** (iOS/iPadOS, tvOS, macOS, otros); ambos solo ocultan filas.
- Selección múltiple e **Instalar seleccionados**, o **Instalar todo** para la biblioteca entera.
- Instalación en un clic, sin volver a subir el archivo al navegador; borrado con confirmación. Los `.pkg` se listan pero no se instalan en iPhone/iPad.

## 10. Instalar en el dispositivo

- Los iPhone/iPad conectados se detectan con `libimobiledevice`; la instalación la hace `ideviceinstaller`.
- **Cola de instalación:** en un dispositivo se instala un paquete cada vez, mientras que varios dispositivos trabajan en paralelo. Las instalaciones en espera muestran su puesto y se pueden cancelar.
- **Sin cable:** los dispositivos en la misma red Wi-Fi aparecen junto a los USB y la instalación usa `ideviceinstaller -n`. La lista se actualiza cada cinco segundos.
- **El emparejamiento empieza solo.** Conecta el cable y desbloquea la pantalla: el iPhone pregunta *¿Confiar en este ordenador?* por su cuenta. Pulsa **Confiar**; el botón **Emparejar** solo sirve si esa pregunta no apareció.
- **¿Por qué no veo el dispositivo por Wi-Fi?** La pestaña indica la causa y el botón de diagnóstico muestra qué herramientas se encontraron, si admiten `-n`, si el servicio Bonjour está activo y qué respondió `idevice_id -n`. En Windows además se ejecuta `netmuxd`: descubre los dispositivos por su cuenta y reenvía el resto al servicio de Apple, de modo que iTunes sigue funcionando igual.
- **El alcance depende de la alimentación.** Con el cargador puesto el teléfono suele responder aunque la pantalla esté bloqueada; con batería suele desaparecer justo entonces, y en modo de bajo consumo casi de inmediato. Desbloquéalo o cárgalo y vuelve en segundos.
- **La tarjeta muestra la batería:** 🔋 con el porcentaje y si está enchufado o con batería; un dispositivo que nunca respondió simplemente no tiene esa línea.
- **Apple TV / tvOS:** el televisor no tiene USB, así que se empareja por red. En el Apple TV abre Ajustes → Mandos y dispositivos → App y dispositivos de control remoto y deja esa pantalla abierta: en ella aparecerá un código.

  Qué puede hacer cada sistema:

  | Sistema | Apple TV en la lista | Emparejamiento | Instalación de `.ipa` | tvOS 26.4+ |
  | --- | --- | --- | --- | --- |
  | Windows | por Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN en la ventana de consola | `ideviceinstaller -n` | ❌ hace falta un Mac con CoreDevice |
  | macOS antiguo sin Xcode | por Wi-Fi (`_apple-mobdev2`) | `idevicepair -w`, PIN en el campo de la GUI | `ideviceinstaller -n` | ❌ hace falta un Mac con CoreDevice |
  | macOS antiguo con Xcode 15+ | CoreDevice (`xcrun devicectl`) | `devicectl manage pair` por identifier, PIN en la GUI | `devicectl device install app` | ✅ |
  | macOS nuevo (26/27) | CoreDevice (`/usr/bin/devicectl`), sin Xcode | `devicectl manage pair` por identifier, PIN en la GUI | `devicectl device install app` | ✅ |

  - **macOS con CoreDevice** — en macOS 26/27 CoreDevice forma parte del sistema y no hace falta Xcode; en macOS anteriores viene con Xcode 15+. El televisor aparece solo en la lista, con la etiqueta «Xcode». Pulsa **Emparejar** e introduce el código de la pantalla: la aplicación encuentra el dispositivo en la red por su cuenta y, tras el código, comprueba que realmente responde, así que un «Emparejado» falso no ocurre.
  - **macOS antiguo sin Xcode y Windows:** el camino es el clásico — **Emparejar** ejecuta `idevicepair -w` y el PIN se escribe en el campo (en Windows, en la ventana de consola que se abre; el comando listo para la carpeta `tools` se muestra al lado). Esto vale para televisores hasta **tvOS 26.4**: desde 26.4 Apple quitó tanto el emparejamiento clásico como el protocolo de instalación antiguo — el televisor solo se anuncia por RemotePairing, y eso solo lo habla CoreDevice. Un televisor con tvOS 26.4 o posterior no se empareja ni desde Windows ni desde un macOS antiguo: hace falta un Mac con CoreDevice.
  - **Para el Apple TV, netmuxd no hace falta.** Encuentra iPhone en la red; el televisor se empareja con CoreDevice o por la vía clásica con PIN.
  - Después la instalación va igual que en un iPhone: elige el dispositivo y pulsa **Instalar**.

## 11. Modo desarrollador

- Desactivado por defecto; no se registra nada hasta activarlo y la preferencia se conserva.
- Muestra cada intercambio entre navegador y servidor: método, ruta, estado HTTP, tiempo y tamaño; al pulsar una fila se ven los cuerpos.
- Filtro por texto, ocultar las llamadas correctas, pausar la grabación y guardar todo el registro o una entrada en un archivo de texto.
- El registro vive solo en la memoria de la pestaña (últimas 200 llamadas) y no se envía a ninguna parte.

## 12. Idioma y tema

- El botón de la cabecera cambia entre español, inglés, ruso, alemán, japonés, vietnamita, hindi y chino; hasta la primera elección la interfaz sigue el idioma del navegador.
- El botón de sol/luna alterna entre tema oscuro y claro, y la elección se recuerda.

---

Versión más detallada, con la solución de problemas de Windows: [English](GUIDE.en.md) · [Русский](GUIDE.ru.md)
