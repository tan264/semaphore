import { expect } from 'chai';
import {
  MAX_EPHEMERAL_HOSTS,
  parseEphemeralHostsCsv,
  validateEphemeralHosts,
} from '@/lib/ephemeralHostsUtils';

describe('ephemeralHostsUtils', () => {
  describe('parseEphemeralHostsCsv', () => {
    it('parses canonical headers and aliases with quoted special characters', () => {
      const csv = [
        '\uFEFFhost,user,pass,port,become_password',
        '10.0.0.1,ubuntu,"p@ss,with""quotes",22,',
        '10.0.0.2,root,rootPass,2222,sudoPass',
      ].join('\r\n');

      const { rows, errors } = parseEphemeralHostsCsv(csv);
      expect(errors).to.deep.equal([]);
      expect(rows).to.have.lengthOf(2);
      expect(rows[0]).to.deep.equal({
        host: '10.0.0.1',
        username: 'ubuntu',
        password: 'p@ss,with"quotes',
        port: '22',
        become_password: '',
      });
      expect(rows[1]).to.deep.equal({
        host: '10.0.0.2',
        username: 'root',
        password: 'rootPass',
        port: '2222',
        become_password: 'sudoPass',
      });
    });

    it('returns error when required columns are missing', () => {
      const { rows, errors } = parseEphemeralHostsCsv('host,username\n10.0.0.1,ubuntu');
      expect(rows).to.deep.equal([]);
      expect(errors).to.have.lengthOf(1);
    });
  });

  describe('validateEphemeralHosts', () => {
    it('validates clean payload and omits optional empty fields', () => {
      const res = validateEphemeralHosts([
        {
          host: '10.0.0.10',
          username: 'ubuntu',
          password: 'secret',
          port: '22',
          become_password: '',
        },
        {
          host: '10.0.0.11',
          username: 'root',
          password: 'pw1',
          port: '',
          become_password: 'pw2',
        },
      ], { required: true });

      expect(res.valid).to.equal(true);
      expect(res.errors).to.deep.equal([]);
      expect(res.payload).to.deep.equal([
        { host: '10.0.0.10', username: 'ubuntu', password: 'secret', port: 22 },
        { host: '10.0.0.11', username: 'root', password: 'pw1', become_password: 'pw2' },
      ]);
    });

    it('rejects duplicate hosts, whitespace, invalid ports, and >500 hosts', () => {
      const dup = validateEphemeralHosts([
        { host: 'vm-1', username: 'u', password: 'p' },
        { host: 'VM-1', username: 'u', password: 'p' },
      ]);
      expect(dup.valid).to.equal(false);

      const space = validateEphemeralHosts([
        { host: '10.0.0.1 bad', username: 'u', password: 'p' },
      ]);
      expect(space.valid).to.equal(false);

      const badPort = validateEphemeralHosts([
        { host: '10.0.0.1', username: 'u', password: 'p', port: '70000' },
      ]);
      expect(badPort.valid).to.equal(false);

      const tooMany = Array.from({ length: MAX_EPHEMERAL_HOSTS + 1 }, (_, i) => ({
        host: `10.0.${Math.floor(i / 250)}.${(i % 250) + 1}`,
        username: 'u',
        password: 'p',
      }));
      expect(validateEphemeralHosts(tooMany).valid).to.equal(false);
    });
  });
});
