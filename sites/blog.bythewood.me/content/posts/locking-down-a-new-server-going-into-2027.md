---
title: Locking down a new server going into 2027
slug: locking-down-a-new-server-going-into-2027
date: 2026-12-13
publish_date: 2026-12-13
tags: security, sysadmin
description: How I set up a new Debian 13 VPS with nothing open but WireGuard, SSH only over the tunnel, a LUKS encrypted volume, encrypted restic backups off the host and some prep for post-quantum and the P-256 news.
cover_image: server-lockdown-ports.webp
---

**NOTE:** There's a section at the end on prepping for the worst, the WireGuard preshared keys, P-256 vs P-384 and where post-quantum stands for SSH and TLS. With Chrome dropping P-256 CAs in March and OpenSSH changing its default key type it's probably the part to read first this month.

I spent most of this year trying to keep my sites running from home and losing. Three power cuts since June, a network that kept dropping me and a lot of evenings fixing port forwards, so last month I gave up and moved everything onto a $5 OVH VPS. A new server sitting on the open internet gets found fast, and in the last 24 hours ufw on mine logged over 4,000 blocked packets from 2,078 different addresses poking at 22, 23, 80, 443, 3389 and a pile of ports for things I've never run. None of that is aimed at me, it's scanners sweeping every address on the internet looking for anything left open.

So here's how I set it up. The internet can reach one UDP port for WireGuard, SSH only answers over the tunnel, anything private lives on a LUKS volume and restic sends encrypted backups somewhere that isn't OVH. None of it is clever and I read through a bunch of other people's guides while doing it and it's roughly where everyone lands, but I wanted the steps written down in one place and kept stupid simple.

Everything below is Debian 13 as a normal user with sudo.

## Find the way back in first

Before you touch anything find your provider's web console, OVH calls theirs KVM and most hosts have something like it, and make sure you can log in through it. I locked myself out of mine before I'd even logged in once, OVH's API took my SSH key by name, said everything was fine and then never installed it, so I got to rebuild the server as my very first step. You will probably lock yourself out at some point doing this and the console is how you get back.

## SSH keys and no passwords

Make a key on your own machine if you don't have one and copy it up while password login still works. Most providers let you paste the public key in when you create the server, which skips the second command.

```shell
ssh-keygen -t ed25519
ssh-copy-id debian@203.0.113.10
```

Always pass `-t`. OpenSSH's development tree switched the default from Ed25519 to ECDSA P-384 on December 3rd and a future release will make you a different key than you're expecting if you leave it off. More on that at the end.

Then turn off everything but keys with a drop-in. Debian reads `/etc/ssh/sshd_config.d/` in order and the first value set wins, so name it `10-` to sort ahead of the `50-cloud-init.conf` some cloud images ship with passwords turned on.

```shell
sudo tee /etc/ssh/sshd_config.d/10-hardening.conf <<'EOF'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
EOF
sudo sshd -t && sudo systemctl reload ssh
```

Keep your current session open and try logging in from a second terminal before you close anything. This is the habit that saves you the most console trips.

## WireGuard

WireGuard is a VPN that's small enough to understand and it's in the kernel, so the server side is a package and a config file. On the server install it and make a key pair.

```shell
sudo apt install wireguard
sudo -i
cd /etc/wireguard
umask 077
wg genkey | tee server.key | wg pubkey > server.pub
wg genpsk > laptop.psk
```

That last line makes a preshared key for the laptop, which I'll explain in the post-quantum section. Make a key pair on your laptop too (the phone and Windows apps make keys for you), then write `/etc/wireguard/wg0.conf` on the server.

```ini
[Interface]
Address = 10.77.0.1/24
ListenPort = 51820
PrivateKey = <server.key>

[Peer]
# laptop
PublicKey = <laptop's public key>
PresharedKey = <laptop.psk>
AllowedIPs = 10.77.0.2/32
```

And the laptop's `/etc/wireguard/wg0.conf`, with the same preshared key.

```ini
[Interface]
Address = 10.77.0.2/32
PrivateKey = <laptop's private key>

[Peer]
PublicKey = <server.pub>
PresharedKey = <laptop.psk>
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

If ping works but SSH connects and then just hangs, the path between you and the server can't carry full size packets. This one got me for a while. Add `MTU = 1280` under `[Interface]` on both ends, and if that still hangs keep going down. I ended up at 1220 since my phone on cellular wouldn't work at 1280 either.

## UFW

Deny everything coming in, then allow WireGuard and anything that arrives over the tunnel.

```shell
sudo apt install ufw
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw allow 51820/udp comment 'wireguard'
sudo ufw allow in on wg0 comment 'everything over wireguard'
```

Before turning it on set a timer that turns it back off in five minutes, in case you got something wrong. It prints a unit name like `run-u42.timer`, so keep that.

```shell
sudo systemd-run --on-active=5m ufw disable
sudo ufw enable
```

Now from a new terminal `ssh debian@10.77.0.1` should work and `ssh -o ConnectTimeout=5 debian@203.0.113.10` should time out. If both are right cancel the timer with `sudo systemctl stop run-u42.timer`, and if not go get a coffee and it'll undo itself.

That's SSH only over WireGuard. You can bind sshd to `10.77.0.1` with `ListenAddress` too but then sshd fails to start any time it beats `wg0` up at boot, so I leave it listening everywhere and let the firewall decide. `sudo ss -tulpn` shows what's actually listening.

**NOTE:** Docker writes its own iptables rules and a published port (`-p 8080:80`) skips UFW entirely, which [Docker's docs](https://docs.docker.com/engine/network/packet-filtering-firewalls/) say plainly. I don't publish any ports and reach my sites through a Cloudflare Tunnel, but if you do publish one bind it to `127.0.0.1:8080:80` or the WireGuard address. [Pro Custodibus](https://www.procustodibus.com/blog/2021/05/wireguard-ufw/) has a good write up on fancier WireGuard and UFW setups.

## Automatic updates

Debian's cloud images ship with unattended-upgrades on, so check `/etc/apt/apt.conf.d/20auto-upgrades` has both lines set to `"1"`. If the file isn't there run `sudo apt install unattended-upgrades` and `sudo dpkg-reconfigure -plow unattended-upgrades`. It won't reboot on its own and I reboot by hand when `/var/run/reboot-required` shows up.

## A LUKS encrypted volume

The data center should wipe or shred drives when they pull them and the big ones say they do, but it doesn't always happen. Morgan Stanley hired a moving company with no data destruction experience to decommission data center hardware, the drives ended up on an auction site with customer data still on them and the [SEC fined them $35 million](https://www.sec.gov/newsroom/press-releases/2022-168) in 2022. [NCIX's old servers](https://www.theregister.com/2018/09/21/ncix_servers_sold/) turned up on Craigslist with years of customer data on them, and studies buying used drives off eBay keep finding [around 40% still hold sensitive data](https://www.ontrack.com/en-au/blog/42-drives-hold-sensitive-data). Your provider's backups and snapshots of your disk sit somewhere you don't control too.

Encrypting the root disk of a VPS means typing a passphrase into the web console every boot, which I wasn't going to do, so I use a LUKS file container mounted at `/srv` and put everything private there. Debian 13 makes LUKS2 with argon2id by default.

```shell
sudo apt install cryptsetup
sudo fallocate -l 20G /var/lib/srv.luks
sudo cryptsetup luksFormat /var/lib/srv.luks
sudo cryptsetup open /var/lib/srv.luks srv
sudo mkfs.ext4 /dev/mapper/srv
sudo cryptsetup close srv
sudo chattr +i /srv
```

That last line makes the empty `/srv` underneath immutable so nothing writes plaintext there while it's locked. Then tell systemd about it, with `noauto` so boot never sits waiting on a passphrase.

```shell
echo 'srv /var/lib/srv.luks none luks,noauto' | sudo tee -a /etc/crypttab
echo '/dev/mapper/srv /srv ext4 noauto,nofail,x-systemd.requires=systemd-cryptsetup@srv.service 0 2' | sudo tee -a /etc/fstab
sudo systemctl daemon-reload
```

After every reboot SSH in over WireGuard and unlock it, which prompts for the passphrase. I keep the passphrase in my password manager and usually do this from my phone. To lock it again unmount and close it.

```shell
sudo systemctl start srv.mount
sudo umount /srv && sudo cryptsetup close srv
```

Swap would page memory out to the plain disk, so I use zram instead. `sudo apt install systemd-zram-generator` and a reboot gives you compressed swap in RAM at half your memory up to 4GB. If you run Docker set `"data-root": "/srv/docker"` in `/etc/docker/daemon.json` so containers and volumes live on the encrypted side.

This only protects drives that leave the building and the provider's copies of your disk. It doesn't protect a running server, since the host can read the VM's memory and the key is sitting right there in it. I'm fine with that, OVH could read my stuff if they really wanted to and I'm just making sure nobody else gets it off a thrown out drive.

## Encrypted backups with restic

Keep backups off your provider. OVH's Strasbourg data center burned down in 2021 and customers who only had backups in the same building lost everything. Back in 2022 I [used Borg](/posts/set-up-automated-server-backups-with-borg/) for this and I've since moved to restic, which encrypts everything before it leaves the server and talks to Backblaze B2 or any S3 storage directly.

The credentials go on the encrypted volume. Keep a copy of the password in your password manager too, since the backups are useless without it and a backup that only exists on the server it's backing up isn't much of a backup.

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

The backup script goes at `/usr/local/bin/backup` with `chmod 700`.

```shell
#!/bin/sh
. /srv/restic/env
restic backup /srv /etc --exclude-caches
restic forget --prune --keep-daily 7 --keep-weekly 4 --keep-monthly 6
```

And a systemd timer runs it nightly. `Requisite=` skips the run if `/srv` is locked instead of trying to unlock it.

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

A backup you've never restored from probably doesn't work, so pull something back once and check the repository every so often.

```shell
sudo -i
. /srv/restic/env
restic snapshots
restic restore latest --target /tmp/restore-test --include /etc/ssh
restic check --read-data-subset=5%
```

If you run SQLite or anything else that writes constantly, stop it or dump it first so the copy is consistent. Debian 13 ships restic 0.18.0, and 0.19.1 is out if you want the newest.

## Prepping for the worst

The first week of December was a weird one for crypto news. On December 3rd Google [announced Chrome will stop trusting](https://groups.google.com/a/ccadb.org/g/public/c/E4M_IG6VT_o) any certificate chain with a P-256 CA key in it starting March 15, 2027, and that same day OpenSSH's development tree switched `ssh-keygen`'s default from Ed25519 to ECDSA P-384. Neither one said why, and there have been rumors since that P-256 is broken with nothing public to back them up. Add the usual worry about traffic being recorded now and decrypted later once someone has a quantum computer, and it seemed worth spending an evening making sure my server doesn't depend on anything I'd regret.

Most of it was already fine, which was a nice surprise. Here's what I checked and what I changed.

### SSH key exchange is already post-quantum

OpenSSH 10 on Debian 13 uses the hybrid `mlkem768x25519-sha256` key exchange by default, so a recorded SSH session can't be cracked later. You can see what you're getting with `-v`.

```shell
$ ssh -v debian@10.77.0.1 2>&1 | grep "kex: algorithm"
debug1: kex: algorithm: mlkem768x25519-sha256
```

If you see `curve25519-sha256` instead, one end is older than OpenSSH 10 and updating it is the fix.

### Drop the P-256 host key

Debian's sshd makes an ECDSA P-256 host key alongside Ed25519 and RSA. If P-256 really did fall, someone in the middle could use it to pretend to be your server. They still couldn't log in as you, since your login is signed with your own key, but there's no reason to keep it around. Give sshd only the Ed25519 host key.

```shell
echo 'HostKey /etc/ssh/ssh_host_ed25519_key' | sudo tee /etc/ssh/sshd_config.d/20-hostkeys.conf
sudo sshd -t && sudo systemctl reload ssh
```

On your own machines tell ssh to never accept a P-256 host key and clear out the ones it's already saved.

```shell
printf 'Host *\n    HostKeyAlgorithms -ecdsa-sha2-nistp256*\n' >> ~/.ssh/config
sed -i '/ecdsa-sha2-nistp256/d' ~/.ssh/known_hosts
```

Do this on every device at once or you'll get host key warnings on the stragglers. To undo it delete the file on the server, reload, and remove the line from `~/.ssh/config`.

### Login keys stay Ed25519 for now

Ed25519 is on Curve25519 and not a NIST curve, so the P-256 news doesn't touch it. It's still a classical signature that a quantum computer could eventually break, but that needs one to exist and be pointed at you live, and a recorded session doesn't help with it. OpenSSH doesn't have a post-quantum login key yet as far as I can tell. If you want to match the new default anyway it's `ssh-keygen -t ecdsa -b 384`, but I'm keeping my Ed25519 keys until there's an actual advisory against them.

### WireGuard preshared keys

WireGuard's handshake is Curve25519, so without a preshared key someone recording your tunnel today could decrypt it once quantum computers are real. The `PresharedKey` lines from the WireGuard section mix a symmetric key into the handshake and that's what the WireGuard paper recommends for post-quantum resistance. Use a different one per peer. If you already have a tunnel running you can add one without restarting anything.

```shell
wg genpsk > peer.psk
sudo wg set wg0 peer <peer's public key> preshared-key peer.psk
sudo wg show wg0 | grep preshared
```

Then put the same key in the peer's config, and add the `PresharedKey =` line to the server's `wg0.conf` so it survives a reboot.

### P-384 certificates

Chrome's cutoff is about the CA keys in the chain and not your own certificate's key, so check what your sites serve.

```shell
$ openssl s_client -connect blog.bythewood.me:443 -showcerts </dev/null 2>/dev/null | grep -E "s:|PKEY"
 0 s:CN=bythewood.me
   a:PKEY: EC, (prime256v1); sigalg: ecdsa-with-SHA384
 1 s:C=US, O=Let's Encrypt, CN=YE1
   a:PKEY: EC, (secp384r1); sigalg: ecdsa-with-SHA384
 2 s:C=US, O=ISRG, CN=Root YE
   a:PKEY: EC, (secp384r1); sigalg: ecdsa-with-SHA384
```

`prime256v1` is P-256 and `secp384r1` is P-384. Everything above my own certificate is P-384 so I'm fine for March. I switched my domains in Cloudflare from Google Trust Services to Let's Encrypt to get there. The leaf is still P-256 since Cloudflare picks that key on the free plan, and if P-256 ever really breaks that's on Cloudflare to fix for everyone. If you run your own certs certbot takes `--key-type ecdsa --elliptic-curve secp384r1` and Caddy takes `key_type p384` in its global options.

### Everything at rest is already fine

LUKS and restic both use AES-256, and quantum computers don't do much against symmetric encryption at that size. Nothing to change there.

That's the whole setup, and it's what's been running my sites since November.
