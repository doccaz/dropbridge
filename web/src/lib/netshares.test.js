import { describe, it, expect } from 'vitest'
import { validate, snippets } from './netshares.js'

const nfs = { kind: 'nfs', server: 'nas.example', remote: '/export/projects', name: 'projects', readOnly: false, nfsVersion: '4.2' }
const smb = { kind: 'smb', server: 'files.example', remote: 'Office docs', name: 'office', readOnly: false, smbVersion: '3.0' }

describe('validate', () => {
  it('accepts ordinary values', () => {
    expect(validate(nfs)).toEqual({})
    expect(validate(smb)).toEqual({})
    expect(validate({ ...nfs, server: '10.0.0.5' })).toEqual({})
    expect(validate({ ...nfs, server: '[fe80::1]' })).toEqual({})
    expect(validate({ ...smb, remote: 'data$' })).toEqual({})
  })
  it('refuses anything that could break out of a file or change what a line means', () => {
    for (const server of ['', 'nas example', 'nas;rm -rf', 'nas"x', "nas'x", 'nas\nx', 'nas,addr=1', '-nas', 'nas/', 'a'.repeat(300)]) expect(validate({ ...nfs, server }).server, JSON.stringify(server)).toBeTruthy()
    for (const remote of ['', 'export', '/a b', '/a"b', "/a'b", '/a\nb', '/a,b', '/../etc', '/a/../b', '/a\\b', '/' + 'x'.repeat(300)]) expect(validate({ ...nfs, remote }).remote, JSON.stringify(remote)).toBeTruthy()
    for (const remote of ['', 'a/b', 'a,b', 'a"b', 'a\nb', 'a\\b', '..']) expect(validate({ ...smb, remote }).remote, JSON.stringify(remote)).toBeTruthy()
    for (const name of ['', '.x', '-x', 'a/b', 'a b', '..', 'a'.repeat(65), 'a\nb', 'a"b']) expect(validate({ ...nfs, name }).name, JSON.stringify(name)).toBeTruthy()
    expect(validate({ ...nfs, kind: 'ftp' }).kind).toBeTruthy()
  })
})

describe('snippets for NFS', () => {
  const s = snippets(nfs, '/shares')
  it('puts the share under the folder dropbridge shares from', () => {
    expect(s.mountPath).toBe('/shares/projects')
  })
  it('docker compose', () => {
    expect(s.compose).toContain('type: nfs')
    expect(s.compose).toContain('addr=nas.example')
    expect(s.compose).toContain('nfsvers=4.2')
    expect(s.compose).toContain('device: ":/export/projects"')
    expect(s.compose).toContain('- net-projects:/shares/projects')
    expect(s.compose).toMatch(/\brw\b/)
  })
  it('read-only is carried through every form', () => {
    const r = snippets({ ...nfs, readOnly: true }, '/shares')
    expect(r.compose).toMatch(/[",]ro[",]/)
    expect(r.compose).not.toMatch(/[",]rw[",]/)
    expect(r.linux).toMatch(/\bro\b/)
    expect(r.kubernetes).toContain('readOnly: true')
  })
  it('kubernetes', () => {
    expect(s.kubernetes).toContain('kind: PersistentVolume')
    expect(s.kubernetes).toContain('server: "nas.example"')
    expect(s.kubernetes).toContain('path: "/export/projects"')
    expect(s.kubernetes).toContain('ReadWriteMany')
    expect(s.kubernetes).toContain('mountPath: /shares/projects')
  })
  it('fstab', () => {
    const line = s.linux.split('\n').find((l) => l.startsWith('nas.example:'))
    const f = line.split(/\s+/)
    expect(f.slice(0, 3)).toEqual(['nas.example:/export/projects', '/shares/projects', 'nfs4'])
    expect(f[3]).toContain('_netdev')
    expect(f[3]).toContain('nofail')
    expect(f[3]).toContain('hard')
    expect(f.slice(4)).toEqual(['0', '0'])
  })
  it('puts an IPv6 server in quotes without the brackets, where YAML would read them as a list', () => {
    const v6 = snippets({ ...nfs, server: '[fe80::1]' }, '/shares')
    expect(v6.kubernetes).toContain('server: "fe80::1"')
    expect(v6.compose).toContain('addr=fe80::1,')
    expect(v6.linux).toContain('[fe80::1]:/export/projects')
  })

  it('uses the nfs type, not nfs4, for version 3', () => {
    const v3 = snippets({ ...nfs, nfsVersion: '3' }, '/shares')
    expect(v3.linux).toMatch(/ nfs /)
    expect(v3.linux).toContain('vers=3')
  })
})

describe('snippets for SMB', () => {
  const s = snippets(smb, '/shares')
  it('never contains a password, user name or secret of its own', () => {
    for (const block of [s.compose, s.kubernetes, s.linux]) {
      expect(block).not.toMatch(/password=(?!\$\{SMB_PASSWORD\}|<)/)
      expect(block).not.toMatch(/username=(?!\$\{SMB_USER\}|<)/)
    }
    expect(s.compose).toContain('${SMB_USER}')
    expect(s.compose).toContain('${SMB_PASSWORD}')
  })
  it('docker compose maps the container user and quotes the share', () => {
    expect(s.compose).toContain('type: cifs')
    expect(s.compose).toContain('device: "//files.example/Office docs"')
    expect(s.compose).toContain('vers=3.0')
    expect(s.compose).toContain('uid=${SHARE_UID:-65532}')
  })
  it('fstab reads credentials from a file and escapes the space', () => {
    const line = s.linux.split('\n').find((l) => l.startsWith('//files.example/'))
    expect(line.split(/\s+/)[0]).toBe('//files.example/Office\\040docs')
    expect(line).toContain('credentials=/etc/dropbridge-office.cred')
    expect(s.linux).toContain('chmod 600')
  })
  it('kubernetes needs the SMB CSI driver and a secret created by hand', () => {
    expect(s.kubernetes).toContain('smb.csi.k8s.io')
    expect(s.kubernetes).toContain('source: //files.example/Office docs')
    expect(s.kubernetes).toContain('kubectl -n dropbridge create secret generic')
    expect(s.kubernetes).toContain('<user>')
  })
})

describe('snippets refuse invalid input', () => {
  it('throws instead of producing something unsafe', () => {
    expect(() => snippets({ ...nfs, server: 'nas;x' }, '/shares')).toThrow()
    expect(() => snippets({ ...smb, remote: 'a/b' }, '/shares')).toThrow()
  })
})
