# Roadmap and ideas

What is done is in the [README](../README.md) and [CHANGELOG](../CHANGELOG.md). This page keeps what has been suggested but
not built, so that it is not lost. Nothing here is promised.

## Ideas noted

| Idea | Why | Size |
|---|---|---|
| **Upload receipts**: after an upload-only customer finishes, a "You sent these files" summary that stays on the page, with names, sizes and checksums | An upload-only link shows nothing once "Clear finished" is pressed (UX finding #18) | S–M |
| **Restore a trashed folder into another share** | Restore only goes back to where it came from, or to another path in the same share | S |
| **A size cap for the trash** (in addition to the age limit) | A trash that is emptied only by age can fill a small volume | S |
| **Virtualised long lists** | The customer page renders every row; it is fine to about 5,000 files, not beyond | M |
| **A real-device pass**: a screen reader, a phone, Safari | Automated checks cover roles, names, contrast and target sizes, not how it feels | S, manual |
| **A built-in SMB client** (no OS mount) | Only if connecting to a Windows file server with nothing mounted becomes essential; see option B below | L |

## Network shares (SMB, NFS) from the admin page

The wish: add or point to a network file share from the admin page, with few dependencies. What is possible depends on
who does the mounting.

**A. The operating system mounts; the admin helps (recommended first step).** dropbridge already shares any folder under
its `--parent`, and `os.Root` works on any mounted file system, so an NFS or SMB mount is just another folder. The
mounting itself is done where it belongs: a Docker volume with `driver_opts` (`type: cifs` or `nfs`), a Kubernetes
NFS or SMB volume, or `fstab` / a systemd mount on a plain host. The admin would get a **Network shares** helper: pick
NFS or SMB, enter server, path and options, and it produces the exact snippet for compose, Kubernetes and fstab; a
**Check** reads `/proc/self/mountinfo`, shows which shared folders are on a network mount (and its type), and warns about
what differs on network file systems (slower renames and listings, stale handles, no atomic no-replace rename). No new
dependency, no extra privilege, no secrets stored by dropbridge.

**B. dropbridge speaks SMB itself.** A pure-Go client ([`go-smb2`](https://pkg.go.dev/github.com/antimatter-studios/go-smb2),
BSD-2-Clause) would let the admin enter `//server/share`, a user and a password, with nothing mounted. The cost is
real: the file layer is built on `os.Root` and `*os.File`, so every operation (listing, ranged reads, staging, finalizing
without overwriting, hashing, zip, preview, the file manager, the trash) would need a storage interface with an SMB
implementation, and the path confinement that `os.Root` gives for free would have to be re-implemented and tested again.
Credentials would have to be stored, so a key and a threat model are needed. It adds one dependency whose maintenance
is unclear (the upstream repository's last push appears to be from 2023 in at least one index; forks exist). SMB 2/3
only; Kerberos support is limited. Roughly a week of careful work, and the largest security surface in the project.

**C. dropbridge mounts shares itself** (running `mount -t cifs` or `mount -t nfs` from the admin). It needs root or
`CAP_SYS_ADMIN`, the `mount.cifs` / NFS helpers (so no distroless image) and turns the admin page into a way to run
privileged commands. Not recommended.

NFS is only realistic through an operating-system mount: the pure-Go NFS clients found are dormant, under unclear
licences (one is GPL), or support only NFSv4 (see
[`willscott/go-nfs-client`](https://pkg.go.dev/github.com/gpu-ninja/go-nfs-client) and
[`go-nfs`](https://pkg.go.dev/github.com/willscott/go-nfs), which is a server).

**Status:** option A is built (the **Network shares** tab, see the README). B and C are not planned.

**Recommendation (written before building A):** build A. It answers "point to network shares through the admin page" for NFS and SMB alike, in a day
or two, with no dependency. Consider B only if a built-in connection to a Windows file server, without any mount, turns
out to be essential.

## Housekeeping that is not code

- Re-check the web-filter categories of the public hostname a few days after submitting; ask each customer which filter
  they use before spending effort on the others.
- Rotate any access tokens that were ever kept in plain text next to the deployment scripts.
