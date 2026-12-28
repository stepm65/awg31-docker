# Security notes

- Never share a profile `.conf`, a subscription link, a private key or a preshared key: each of them can grant VPN access. The panel's subscription link contains the client's private key in effect, so treat it like a password.
- The console listens on `127.0.0.1` of the Docker host by default. Do not publish its port to the internet; if you need remote access, put it behind a properly secured HTTPS reverse proxy and set `TRUSTED_PROXIES`.
- The container needs `NET_ADMIN` and `/dev/net/tun` and runs as root inside the container (`awg-quick` manages interfaces and routes). In `docker-compose.yml` all capabilities are dropped except `NET_ADMIN` (interfaces, routes, iptables), `NET_RAW` (the health probe binds to an interface, needed on kernels before 5.7) and `NET_BIND_SERVICE` (the DNS forwarder listens on port 53); `no-new-privileges` is on. On MikroTik the container is privileged, see [docs/SECURITY.md](docs/SECURITY.md).
- Do not commit the contents of the data volume (`/data`: profiles, `state.json`, TLS key), secret files or `.conf` files. The repository `.gitignore` and `.dockerignore` already exclude them.
- The project has not been independently security-audited. CI starts the image and passes client traffic through a real tunnel and a virtual RouterOS (CHR); ARM routers are not tested there. See "Остаточные риски" in [docs/SECURITY.md](docs/SECURITY.md).
- Report vulnerabilities privately to the repository owner through GitHub (Security → Report a vulnerability) instead of a public issue.

The full list of problems found in the prototype, how each is fixed here and which test pins it down: [docs/SECURITY.md](docs/SECURITY.md) (Russian).
