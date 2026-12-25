# OpenStack Image Builder

A single-binary web wizard that builds and locally verifies OpenStack VM images. Automation covers profile configuration through a local QEMU SeaBIOS boot check. `openstack image create` and `openstack image set --protected` commands are generated for the operator and are never executed by the wizard.

## Architecture

- Backend: Go standard library plus `gopkg.in/yaml.v3`
- Frontend: React + TypeScript + Vite
- Delivery: the compiled frontend is embedded with `embed.FS` into one Linux `amd64` binary
- Default listen address: `127.0.0.1:8080`

Built-in profiles:

| Profile | Notes |
|---|---|
| `ubuntu-24.04` (default) | Forbid `virt-resize` and 10 GiB padding; keep GPT `p14/p15/p16/p1`; virtual size must stay in `[1, 10)` GiB |
| `ubuntu-26.04` | After conversion, grow `+2 GiB`, then `growpart` + `resize2fs` |
| `rocky-10.3` | GPT with 4 partitions and xfs root; run `guestfish selinux-relabel` after chroot |
| `openeuler-24.03-lts-sp4` | MBR 40 GiB image, optional 8 GiB shrunk variant; bind a sanitized guest `/proc/cmdline`; rebuild initramfs with `dracut -f --no-hostonly`; install `hostname`; lock root with `usermod -p '!'` |

Default customization values are generic placeholders:

- Temporary build DNS: `192.0.2.10`, `192.0.2.11`
- CA files: `/root/image-build/OrgRootCA.crt`, `/root/image-build/CloudCA.crt`
- Welcome banner: `Welcome to Example Cloud Elastic Compute Service !`
- Glance project: `images`

Replace these with values from your own environment before a real build.

## Build

Requires Go 1.22+ and Node.js 20+.

```bash
make all
```

Output: `dist/openstack-image-builder`

Tests and frontend typecheck:

```bash
go test ./...
cd web && npm install && npm run build
```

## Deploy

A real build needs root for `qemu-nbd`, mounts, and `chroot`.

```bash
sudo install -m 0755 dist/openstack-image-builder /usr/local/bin/openstack-image-builder
sudo install -m 0644 deploy/openstack-image-builder.service /etc/systemd/system/openstack-image-builder.service
sudo mkdir -p /root/image-build
sudo cp /path/to/OrgRootCA.crt /path/to/CloudCA.crt /root/image-build/
sudo systemctl daemon-reload
sudo systemctl enable --now openstack-image-builder.service
```

The service listens on localhost only. Reach it through an SSH tunnel:

```bash
ssh -L 8080:127.0.0.1:8080 root@image-builder.example.com
```

Then open `http://127.0.0.1:8080`.

Optional flags:

```bash
/usr/local/bin/openstack-image-builder --listen 127.0.0.1:8080 --workdir /root/image-build
```

## Dry-Run / Simulation Mode

On a Linux machine without root, `/dev/nbd`, KVM, or multi-GB images, dry-run still exercises the 6-step wizard, SSE logs, screenshot preview, and Glance command generator:

```bash
./dist/openstack-image-builder --dry-run --listen 127.0.0.1:8080 --workdir ./data
```

The UI also has a Dry-Run toggle. Dry-run does not download upstream images and does not run `openstack` commands.

## Runtime layout

Each run writes:

```text
<workdir>/runs/<run-id>/state.json
<workdir>/runs/<run-id>/logs/step-N.log
<workdir>/runs/<run-id>/screenshots/qemu-bios-*.png
```

Refreshing the browser restores the current step and logs from run history. On success, failure, cancellation, `SIGINT`, or `SIGTERM`, the process unmounts bind mounts, disconnects `qemu-nbd`, and stops QEMU child processes.

## Security boundary

- Passwords, SSH private keys, and tokens are never written into the image or logs
- Glance upload is not executed, and existing protected images are not modified
- The HTTP server binds to `127.0.0.1` by default

## License

MIT. See [LICENSE](LICENSE).
