// Snippets that mount an NFS or SMB share where dropbridge can share it. dropbridge never mounts anything itself:
// the operating system or the container runtime does, with the secrets kept out of these files. Everything typed
// into the form is validated first, so a value can never break out of the line or file it is placed in.

const HOST = /^(?=.{1,253}$)[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?$/
const HOST6 = /^\[[0-9A-Fa-f:.]{2,45}\]$/
const NFS_PATH = /^\/[A-Za-z0-9._@+\-/]{0,254}$/
const SMB_SHARE = /^[A-Za-z0-9._$ -]{1,80}$/
const NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/
export const NFS_VERSIONS = ['4.2', '4.1', '4.0', '3']
export const SMB_VERSIONS = ['3.1.1', '3.0', '2.1']

/** {field: message} for every value that is not acceptable; {} when the form is fine. */
export function validate(f) {
  const e = {}
  if (f.kind !== 'nfs' && f.kind !== 'smb') e.kind = 'Choose NFS or SMB.'
  if (!(HOST.test(f.server || '') || HOST6.test(f.server || ''))) e.server = 'Enter the server as a name or an IP address, for example nas.example.'
  if (f.kind === 'nfs') {
    if (!NFS_PATH.test(f.remote || '') || (f.remote || '').split('/').includes('..')) e.remote = 'Enter the exported path, starting with /, with letters, digits and . _ - @ + only (no spaces).'
    if (f.nfsVersion && !NFS_VERSIONS.includes(f.nfsVersion)) e.nfsVersion = 'Unknown NFS version.'
  } else if (f.kind === 'smb') {
    if (!SMB_SHARE.test(f.remote || '') || f.remote === '.' || f.remote === '..') e.remote = 'Enter the share name only (no slashes), with letters, digits, spaces and . _ - $ only.'
    if (f.smbVersion && !SMB_VERSIONS.includes(f.smbVersion)) e.smbVersion = 'Unknown SMB version.'
  }
  if (!NAME.test(f.name || '')) e.name = 'Enter a folder name: letters, digits, . _ - (up to 64, starting with a letter or digit).'
  return e
}

const key = (name) => 'net-' + name.replace(/[^A-Za-z0-9_.-]/g, '-')
const addrOf = (server) => server.replace(/^\[|\]$/g, '')

function nfsSnippets(f, mountPath) {
  const v = f.nfsVersion || '4.2'
  const ro = !!f.readOnly
  const k = key(f.name)
  const compose = `# Add to compose.yaml (merge into the existing "volumes:" and the dropbridge service)
volumes:
  ${k}:
    driver: local
    driver_opts:
      type: nfs
      o: "addr=${addrOf(f.server)},nfsvers=${v},hard,timeo=600,${ro ? 'ro' : 'rw'}"
      device: ":${f.remote}"

services:
  dropbridge:
    volumes:
      - ${k}:${mountPath}
`
  const kubernetes = `# Needs nothing installed: the NFS volume type is built into Kubernetes.
apiVersion: v1
kind: PersistentVolume
metadata:
  name: dropbridge-${k}
spec:
  capacity:
    storage: 1Ti          # informational for NFS
  accessModes: [${ro ? 'ReadOnlyMany' : 'ReadWriteMany'}]
  persistentVolumeReclaimPolicy: Retain
  mountOptions: [nfsvers=${v}, hard, timeo=600]
  nfs:
    server: "${addrOf(f.server)}"
    path: "${f.remote}"
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: dropbridge-${k}
  namespace: dropbridge
spec:
  accessModes: [${ro ? 'ReadOnlyMany' : 'ReadWriteMany'}]
  storageClassName: ""
  volumeName: dropbridge-${k}
  resources:
    requests:
      storage: 1Ti
---
# In the Deployment (deploy/harvester/dropbridge.yaml): under the dropbridge container
volumeMounts:
  - name: ${k}
    mountPath: ${mountPath}${ro ? '\n    readOnly: true' : ''}
# and under spec.template.spec
volumes:
  - name: ${k}
    persistentVolumeClaim:
      claimName: dropbridge-${k}${ro ? '\n      readOnly: true' : ''}
`
  const fstype = v === '3' ? 'nfs' : 'nfs4'
  const linux = `# Run as root, and use the folder you start dropbridge with (--parent) instead of /shares if it differs
mkdir -p ${mountPath}
# Add to /etc/fstab (one line):
${f.server}:${f.remote} ${mountPath} ${fstype} ${ro ? 'ro' : 'rw'},hard,timeo=600,vers=${v},_netdev,nofail,x-systemd.automount,x-systemd.idle-timeout=300 0 0
systemctl daemon-reload && mount ${mountPath}
`
  return { compose, kubernetes, linux }
}

function smbSnippets(f, mountPath) {
  const v = f.smbVersion || '3.0'
  const ro = !!f.readOnly
  const k = key(f.name)
  const share = `//${f.server}/${f.remote}`
  const cred = `/etc/dropbridge-${f.name}.cred`
  const compose = `# Add to compose.yaml (merge into the existing "volumes:" and the dropbridge service)
# and put the account in the .env file next to it, not here:
#   SMB_USER=<user>
#   SMB_PASSWORD=<password>
volumes:
  ${k}:
    driver: local
    driver_opts:
      type: cifs
      o: "username=\${SMB_USER},password=\${SMB_PASSWORD},vers=${v},uid=\${SHARE_UID:-65532},gid=\${SHARE_GID:-65532},file_mode=0664,dir_mode=0775,${ro ? 'ro' : 'rw'}"
      device: "${share}"

services:
  dropbridge:
    volumes:
      - ${k}:${mountPath}
`
  const kubernetes = `# Needs the SMB CSI driver (https://github.com/kubernetes-csi/csi-driver-smb), and a secret made by hand
# so the password never sits in a file:
#   kubectl -n dropbridge create secret generic smbcreds-${f.name} --from-literal=username=<user> --from-literal=password=<password>
apiVersion: v1
kind: PersistentVolume
metadata:
  name: dropbridge-${k}
spec:
  capacity:
    storage: 1Ti
  accessModes: [${ro ? 'ReadOnlyMany' : 'ReadWriteMany'}]
  persistentVolumeReclaimPolicy: Retain
  mountOptions: [vers=${v}, uid=65532, gid=65532, file_mode=0664, dir_mode=0775${ro ? ', ro' : ''}]
  csi:
    driver: smb.csi.k8s.io
    volumeHandle: dropbridge-${k}
    volumeAttributes:
      source: ${share}
    nodeStageSecretRef:
      name: smbcreds-${f.name}
      namespace: dropbridge
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: dropbridge-${k}
  namespace: dropbridge
spec:
  accessModes: [${ro ? 'ReadOnlyMany' : 'ReadWriteMany'}]
  storageClassName: ""
  volumeName: dropbridge-${k}
  resources:
    requests:
      storage: 1Ti
---
# In the Deployment (deploy/harvester/dropbridge.yaml): under the dropbridge container
volumeMounts:
  - name: ${k}
    mountPath: ${mountPath}${ro ? '\n    readOnly: true' : ''}
# and under spec.template.spec
volumes:
  - name: ${k}
    persistentVolumeClaim:
      claimName: dropbridge-${k}${ro ? '\n      readOnly: true' : ''}
`
  const linux = `# Run as root, and use the folder you start dropbridge with (--parent) instead of /shares if it differs
mkdir -p ${mountPath}
# The account goes in a file only root can read (not in /etc/fstab):
install -m 600 /dev/null ${cred}
# then put these lines in ${cred}:
#   username=<user>
#   password=<password>
#   domain=<domain, if there is one>
chmod 600 ${cred}
# Add to /etc/fstab (one line; the share name has its spaces written as \\040):
${share.replace(/ /g, '\\040')} ${mountPath} cifs credentials=${cred},vers=${v},uid=65532,gid=65532,file_mode=0664,dir_mode=0775,${ro ? 'ro' : 'rw'},_netdev,nofail,x-systemd.automount,x-systemd.idle-timeout=300 0 0
systemctl daemon-reload && mount ${mountPath}
`
  return { compose, kubernetes, linux }
}

/** The three forms of the snippet for a validated form; throws with the first problem otherwise. */
export function snippets(f, parent) {
  const errors = validate(f)
  const first = Object.values(errors)[0]
  if (first) throw new Error(first)
  const mountPath = `${parent.replace(/\/+$/, '')}/${f.name}`
  return { mountPath, ...(f.kind === 'nfs' ? nfsSnippets(f, mountPath) : smbSnippets(f, mountPath)) }
}
