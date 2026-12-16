# Ansible Deployment

Ansible playbooks and roles for deploying WebKit applications to DigitalOcean VMs.

## Usage

This directory is automatically copied to user repositories during VM deployment workflows. When a project with a VM-based app is released, the GitHub Actions workflow:

1. Reads `webkit_version` from the user's `app.json`
2. Checks out this WebKit repository at that version
3. Copies this `platform/ansible` directory into the workspace
4. Runs the playbook with app-specific configuration

## Structure

```
platform/ansible/
├── ansible.cfg             # Ansible configuration
├── playbooks/
│   ├── maintenance.yaml   # Weekly maintenance (package upgrades, reboots)
│   └── server.yaml        # Main deployment playbook
└── roles/                 # Ansible roles
    ├── certbot/           # SSL certificate management
    ├── digitalocean-metrics/ # DigitalOcean monitoring agent
    ├── docker/            # Docker installation and setup
    ├── fail2ban/          # Security and intrusion prevention
    ├── nginx/             # Reverse proxy configuration
    ├── tools/             # System utilities
    ├── ufw/               # Firewall configuration
    └── webkit/            # WebKit app deployment
```

## The Playbook

The `server.yaml` playbook configures a production-ready server with:
- Security hardening (UFW, fail2ban)
- DigitalOcean metrics agent (auto-detects DigitalOcean, skips installation on other platforms)
- Docker and container orchestration
- Nginx reverse proxy with SSL (certbot)
- Application deployment with environment variable decryption (SOPS/Age)

All configuration is passed via variables from the workflow, sourced from the user's `app.json`.

## Maintenance

The `maintenance.yaml` playbook runs weekly from the generated `server-maintenance` workflow. It:

- Upgrades all packages. The deploy playbook never does this, so a release cannot reboot the server.
- Reboots only when `/var/run/reboot-required` exists. Pass `-e skip_reboot=true` to report a pending reboot without rebooting.
- Waits for the app to respond on `http://localhost:{docker_port}{health_check_path}` and fails, with Docker Swarm diagnostics, if it does not respond within five minutes.
- Renews certificates and checks disk, Nginx, Docker Swarm, fail2ban and UFW.
