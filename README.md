# xlx-observatory

A web dashboard for the XLX multiprotocol amateur radio reflector,
[xlxd](https://github.com/LX3JL/xlxd). It replaces the PHP dashboard
that ships with xlxd with a single Go program and no PHP.

- **Users:** who was heard, when, through which node or peer, and on
  which module, with the nodes linked to each module.
- **Repeaters & nodes:** linked repeaters, hotspots and dongles, with their
  band, protocol and module.
- **Peers:** linked reflectors, with links to their dashboards.
- **Modules:** how to reach each module from D-Star (URCALL and DTMF), DMR
  and YSF.
- **Reflectors:** every reflector in the XLX directory, up or down.

Pages update live: stations going on and off the air show within a moment,
from xlxd's monitor. Times are shown in each visitor's own time zone, and
the page says which one.

The dashboard also registers the reflector with the XLX directory
("calling home") on its own timer, whether or not anyone is viewing it.

## Install

On Debian 13 (trixie), from a package built with `make podman-deb`:

    apt install ./xlx-observatory_1.0.0-1.deb13_amd64.deb

Then:

1. Edit `/etc/xlx-observatory/xlx-observatory.ini`. Every setting is
   described there. The defaults match the xlxd Debian package's paths.
2. Start it: `systemctl enable --now xlx-observatory`. It serves on
   `127.0.0.1:8090`.
3. Publish it with nginx or Apache. Example configurations are in
   `/usr/share/doc/xlx-observatory/examples/`. Live updates use a
   long-lived `/events` stream, which the proxy must not buffer; the
   examples set that up. They also leave `/.well-known/acme-challenge/` to the web
   server, so certbot's `--webroot` mode can issue and renew certificates.

The dashboard serves a `robots.txt` that lets search engines index the
front page, so the reflector can be found by name, and keeps them off
the rest.

It runs as the system user `xlx-observatory` and needs to read
`/var/log/xlxd.xml`, `/run/xlxd/xlxd.pid` and `/etc/xlxd/xlxd.interlink`.
All are world-readable in the xlxd package.

## Your own reflector logo

XLX Observatory's product mark remains in the header. The reflector identity
next to it can use your own image:

1. Copy it into `/etc/xlx-observatory`, e.g. `logo.png`. PNG, JPEG, GIF,
   WebP and SVG work, up to 1 MB. The service can't read files in
   `/home`, and the file must be readable by the `xlx-observatory` user
   (`chmod 644` is fine).
2. Set `LOGO_PATH=/etc/xlx-observatory/logo.png` in the `[Page]` section
   and restart: `systemctl restart xlx-observatory`.

The logo is shrunk to fit a 220 × 56 pixel box, keeping its shape, so a
tall image can't push the header out of line (on phones the box is
140 × 44). A wide logo fills more of the box than a square one. For
sharp edges on high-resolution screens, make the image up to twice the
box (440 × 112) or use SVG. To change it later, replace the file and
reload the page; no restart is needed. If the file is missing, too big
or not an image type, the reflector name is shown without an image.

## Your own header logo, name and colors

The top left of every page shows the XLX Observatory symbol and name.
You can put your own there. The XLX Observatory and Packet Warriors
marks stay in the footer either way.

- `HEADER_LOGO_PATH=/etc/xlx-observatory/header-logo.svg` in `[Page]`
  replaces the symbol. The same image types, 1 MB limit and file rules
  apply as for `LOGO_PATH`; it is shrunk to fit 160 × 40 pixels
  (110 × 34 on phones). One image serves both light and dark themes, so
  choose one that reads on both.
- `HEADER_NAME=Example Radio Club` replaces the XLX OBSERVATORY wordmark.

Restart after changing either setting. To change the image later,
replace the file and reload the page.

For colors, edit `/etc/xlx-observatory/custom.css`. It is loaded after
the built-in styles and, as installed, changes nothing. It lists every
color the pages use, for both light and dark, with what each one
colors, plus a worked example. Uncomment the lines you want and reload
the page; no restart is needed. `CUSTOM_CSS_PATH` points somewhere
else, or leave it empty to turn it off. dpkg keeps your edits on
upgrade.

The dashboard vendors the Packet Warriors Carbon & Signal design tokens, XLX
Observatory artwork, and IBM Plex webfonts in the Go binary. No CDN or other
third-party asset host is contacted to render the interface.

## Moving from the PHP dashboard

1. **Keep the directory hash.** The PHP dashboard keeps the reflector's
   private key for the XLX directory in `callinghome.php`. Point
   `IMPORT_HASH_PATH` at that file (the default is
   `/etc/xlxd/callinghome.php`). Installing the package copies the key to
   `/etc/xlx-observatory/callinghome.hash`, and the PHP file isn't needed
   after that. If there's no PHP file, a new key is made. Either way it's
   in `/etc`, so back it up with the rest: a rebuilt reflector with a
   different key can't register with the directory. If you install
   xlx-observatory before the PHP file is in place, remove the new hash
   file and run `dpkg-reconfigure xlx-observatory` to import it.
2. Copy your settings over from `config.inc.php`: `ContactEmail`,
   `CustomTXT`, `ModuleNames`, the IP display options, and the calling-home
   country, comment, dashboard URL and override IP.
3. Turn off the PHP dashboard's calling home, including any cron job that
   loads `index.php?callhome=1`. Only one program should register the
   reflector.
4. Point the web server at xlx-observatory instead of PHP.

The `users-banner.php` snippet becomes `BANNER_PATH`, an HTML file.

What the PHP dashboard had and this one doesn't: the vnstat traffic page
(vnstat 2 dropped the interface it used), the D-Star live iframe, and the
live log page.

## How it gets its data

| Source | Used for |
|---|---|
| `/var/log/xlxd.xml` | Everything on the Users, Repeaters & nodes and Peers pages. xlxd rewrites it every 10 seconds; the dashboard checks for changes every 2. |
| xlxd's JSON monitor, UDP 10001 | Who is on the air, as it happens. xlxd serves one monitor at a time. |
| `/run/xlxd/xlxd.pid` and `/proc` | Service uptime |
| `/etc/xlxd/xlxd.interlink` | XLX peerings, sent when calling home |
| `xlxapi.rlx.lu` | The reflector list, and registering this reflector |

## Building

Needs Go 1.24 or later. There are no dependencies outside the standard
library.

    make build        # build/xlx-observatory
    make test
    make podman-deb   # Debian package, in ../_debs
    make deb          # Debian package, in this environment

`builder/localbuild.sh -a arm64` builds for another architecture under
qemu.

## License

GPL-3.0-or-later. The callsign prefix table and the flag images come from
the xlxd dashboard, also GPL-3.0.
