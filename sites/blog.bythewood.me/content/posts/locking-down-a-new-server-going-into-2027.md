---
title: Locking down a new server going into 2027
slug: locking-down-a-new-server-going-into-2027
date: 2026-12-13
publish_date: 2026-12-13
tags: security, sysadmin
description: How I set up a new Debian 13 VPS with nothing open but WireGuard, SSH only over the tunnel, a LUKS encrypted volume and encrypted restic backups off the host.
cover_image: server-lockdown-ports.webp
---

I moved everything I run onto a small OVH VPS last month and set it up the way I'd set up any new server going into 2027. The internet can reach one UDP port for WireGuard, SSH only answers over the tunnel, anything private lives on a LUKS volume and restic sends encrypted backups somewhere that isn't OVH. None of it is new and most of it is a handful of commands, and after reading through what other people have written on this it's roughly where everyone lands.

Everything below is Debian 13 as a normal user with sudo. Before you start find your provider's web console, OVH calls theirs KVM and most hosts have something like it, and make sure you can log in through it since that's the way back in if you lock yourself out.

## SSH keys and no passwords

Make a key on your own machine if you don't have one and copy it up while password login still works. Most providers let you paste the public key in when you create the server, which skips the second command.

```shell
ssh-keygen -t ed25519
ssh-copy-id debian@203.0.113.10
```

Then turn off everything but keys with a drop-in. Debian reads `/etc/ssh/sshd_config.d/` in order and the first value set wins, so name it `10-` to sort ahead of the `50-cloud-init.conf` some cloud images ship with passwords turned on.

```shell
sudo tee /etc/ssh/sshd_config.d/10-hardening.conf <<'EOF'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
EOF
sudo sshd -t && sudo systemctl reload ssh
```

Keep your current session open and try logging in from a second terminal before you close anything.

## WireGuard

On the server, install it and make a key pair.

```shell
sudo apt install wireguard
sudo -i
cd /etc/wireguard
umask 077
wg genkey | tee server.key | wg pubkey > server.pub
```

Do the same on your laptop (the phone and Windows apps make keys for you), then write `/etc/wireguard/wg0.conf` on the server.

```ini
[Interface]
Address = 10.77.0.1/24
ListenPort = 51820
PrivateKey = <server.key>

[Peer]
# laptop
PublicKey = <laptop's public key>
AllowedIPs = 10.77.0.2/32
```

And the laptop's `/etc/wireguard/wg0.conf`.

```ini
[Interface]
Address = 10.77.0.2/32
PrivateKey = <laptop's private key>

[Peer]
PublicKey = <server.pub>
Endpoint = 203.0.113.10:51820
AllowedIPs = 10.77.0.1/32
PersistentKeepalive = 25
```

Bring it up on both ends and test it.

```shell
sudo systemctl enable --now wg-quick@wg0   # server
sudo wg-quick up wg0                       # laptop
ping 10.77.0.1
ssh debian@10.77.0.1
```

If ping works but SSH hangs after connecting, the path between you and the server can't carry full size packets. Add `MTU = 1280` under `[Interface]` on both ends, I had to go down to 1220 from home. You can also run `wg genpsk` and put the result as `PresharedKey =` in both peer blocks, which adds a symmetric key on top as a hedge against quantum computers breaking the key exchange later.

## UFW

Deny everything coming in, then allow WireGuard and anything that arrives over the tunnel.

```shell
sudo apt install ufw
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw allow 51820/udp comment 'wireguard'
sudo ufw allow in on wg0 comment 'everything over wireguard'
```

Before turning it on set a timer that turns it off again in five minutes, in case you got something wrong. It prints a unit name like `run-u42.timer`, so keep that.

```shell
sudo systemd-run --on-active=5m ufw disable
sudo ufw enable
```

Now from a new terminal `ssh debian@10.77.0.1` should work and `ssh -o ConnectTimeout=5 debian@203.0.113.10` should time out. If both are right cancel the timer with `sudo systemctl stop run-u42.timer`, and if not just wait five minutes.

That's SSH only over WireGuard. You can bind sshd to `10.77.0.1` with `ListenAddress` too but then sshd fails to start any time it beats `wg0` up at boot, so I leave it listening everywhere and let the firewall decide. Run `sudo ss -tulpn` to see what's actually listening.

**NOTE:** Docker writes its own iptables rules and a published port (`-p 8080:80`) skips UFW entirely, which [Docker's docs](https://docs.docker.com/engine/network/packet-filtering-firewalls/) say plainly. I don't publish any ports and reach everything through a Cloudflare Tunnel, but if you do publish one bind it to `127.0.0.1:8080:80` or the WireGuard address. [Pro Custodibus](https://www.procustodibus.com/blog/2021/05/wireguard-ufw/) has a good write up on more involved WireGuard and UFW setups.

## Automatic updates

Debian's cloud images ship with unattended-upgrades on, so check `/etc/apt/apt.conf.d/20auto-upgrades` has both lines set to `"1"`. If the file isn't there run `sudo apt install unattended-upgrades` and `sudo dpkg-reconfigure -plow unattended-upgrades`. It won't reboot on its own and I reboot by hand when `/var/run/reboot-required` shows up.

## A LUKS encrypted volume

The data center should wipe or shred drives when they pull them and the big ones say they do, but it doesn't always happen. Morgan Stanley hired a moving company with no data destruction experience to decommission data center hardware, the drives ended up on an auction site with customer data still on them and the [SEC fined them $35 million](https://www.sec.gov/newsroom/press-releases/2022-168) in 2022. [NCIX's old servers](https://www.theregister.com/2018/09/21/ncix_servers_sold/) turned up on Craigslist with years of customer data, and studies buying used drives off eBay keep finding [around 40% still hold sensitive data](https://www.ontrack.com/en-au/blog/42-drives-hold-sensitive-data). Your provider's backups and snapshots of your disk sit somewhere you don't control too.

Encrypting the root disk of a VPS means typing a passphrase into the web console every boot, so I use a LUKS file container mounted at `/srv` and put everything private there. Debian 13 makes LUKS2 with argon2id by default.

```shell
sudo apt install cryptsetup
sudo fallocate -l 20G /var/lib/srv.luks
sudo cryptsetup luksFormat /var/lib/srv.luks
sudo cryptsetup open /var/lib/srv.luks srv
sudo mkfs.ext4 /dev/mapper/srv
sudo cryptsetup close srv
sudo chattr +i /srv
```

That last line makes the empty `/srv` underneath immutable so nothing writes plaintext there while it's locked. Then tell systemd about it, with `noauto` so boot never waits on a passphrase.

```shell
echo 'srv /var/lib/srv.luks none luks,noauto' | sudo tee -a /etc/crypttab
echo '/dev/mapper/srv /srv ext4 noauto,nofail,x-systemd.requires=systemd-cryptsetup@srv.service 0 2' | sudo tee -a /etc/fstab
sudo systemctl daemon-reload
```

After every reboot SSH in over WireGuard and unlock it, which prompts for the passphrase. To lock it again unmount and close it.

```shell
sudo systemctl start srv.mount
sudo umount /srv && sudo cryptsetup close srv
```

Swap would page memory out to the plain disk, so I use zram instead. `sudo apt install systemd-zram-generator` and a reboot gives you compressed swap in RAM at half your memory up to 4GB. If you run Docker set `"data-root": "/srv/docker"` in `/etc/docker/daemon.json` so containers and volumes live on the encrypted side.

This only protects drives that leave the building and the provider's copies of your disk. It doesn't protect a running server, since the host can read the VM's memory and the key is sitting there.

## Encrypted backups with restic

Keep backups off your provider. OVH's Strasbourg data center burned down in 2021 and customers who only had backups in the same building lost everything. I use Backblaze B2 but any S3 compatible storage works, and restic encrypts everything before it leaves the server.

The credentials go on the encrypted volume, and keep a copy of the password in your password manager since the backups are useless without it.

```shell
sudo apt install restic
sudo mkdir /srv/restic
sudo sh -c 'head -c 32 /dev/urandom | base64 > /srv/restic/password'
sudo tee /srv/restic/env <<'EOF'
export B2_ACCOUNT_ID=your-key-id
export B2_ACCOUNT_KEY=your-application-key
export RESTIC_REPOSITORY=b2:your-bucket:server
export RESTIC_PASSWORD_FILE=/srv/restic/password
EOF
sudo chmod 600 /srv/restic/*
sudo sh -c '. /srv/restic/env && restic init'
```

The backup script, at `/usr/local/bin/backup` with `chmod 700`.

```shell
#!/bin/sh
. /srv/restic/env
restic backup /srv /etc --exclude-caches
restic forget --prune --keep-daily 7 --keep-weekly 4 --keep-monthly 6
```

And a systemd timer to run it nightly. `Requisite=` skips the run if `/srv` is locked instead of trying to unlock it.

```ini
# /etc/systemd/system/backup.service
[Unit]
Description=restic backup
Requisite=srv.mount
After=srv.mount

[Service]
Type=oneshot
ExecStart=/usr/local/bin/backup

# /etc/systemd/system/backup.timer
[Timer]
OnCalendar=daily
Persistent=true
RandomizedDelaySec=1h

[Install]
WantedBy=timers.target
```

```shell
sudo systemctl enable --now backup.timer
sudo systemctl start backup.service
```

A backup you've never restored from probably doesn't work, so try pulling something back and check the repository every so often.

```shell
sudo -i
. /srv/restic/env
restic snapshots
restic restore latest --target /tmp/restore-test --include /etc/ssh
restic check --read-data-subset=5%
```

If you run SQLite databases or anything else that writes constantly, stop it or dump it first so the copy is consistent. Debian 13 ships restic 0.18.0, and 0.19.1 is out if you want the newest.

That's the whole setup, it's been running on my server since November without any trouble.
