export const MAX_EPHEMERAL_HOSTS = 500;

export function createEmptyHostRow() {
  return {
    host: '',
    username: '',
    password: '',
    port: '',
    become_password: '',
  };
}

export function isRowEmpty(row) {
  if (!row) return true;
  return (
    !String(row.host || '').trim()
    && !String(row.username || '').trim()
    && !String(row.password || '')
    && !String(row.port || '').trim()
    && !String(row.become_password || '')
  );
}

/**
 * RFC 4180 compliant CSV line/record parser that supports quoted fields,
 * escaped quotes (""), and CRLF/LF line endings.
 */
function parseCsvRecords(text) {
  const cleaned = String(text || '').replace(/^\uFEFF/, '');
  const records = [];
  let row = [];
  let field = '';
  let inQuotes = false;

  for (let i = 0; i < cleaned.length; i += 1) {
    const ch = cleaned[i];
    if (inQuotes) {
      if (ch === '"') {
        if (cleaned[i + 1] === '"') {
          field += '"';
          i += 1;
        } else {
          inQuotes = false;
        }
      } else {
        field += ch;
      }
    } else if (ch === '"') {
      inQuotes = true;
    } else if (ch === ',') {
      row.push(field);
      field = '';
    } else if (ch === '\r') {
      if (cleaned[i + 1] === '\n') {
        i += 1;
      }
      row.push(field);
      records.push(row);
      row = [];
      field = '';
    } else if (ch === '\n') {
      row.push(field);
      records.push(row);
      row = [];
      field = '';
    } else {
      field += ch;
    }
  }

  if (inQuotes) {
    throw new Error('CSV contains an unclosed quoted field');
  }

  if (field.length > 0 || row.length > 0) {
    row.push(field);
    records.push(row);
  }

  return records.filter((r) => r.some((cell) => cell.trim() !== ''));
}

const HEADER_ALIASES = {
  host: 'host',
  hostname: 'host',
  ip: 'host',
  username: 'username',
  user: 'username',
  password: 'password',
  pass: 'password',
  port: 'port',
  become_password: 'become_password',
  sudo_password: 'become_password',
};

/**
 * Parses CSV text into an array of ephemeral host row objects.
 * Supports header aliases: host, username/user, password/pass, port, become_password.
 */
export function parseEphemeralHostsCsv(csvText) {
  const records = parseCsvRecords(csvText);
  if (records.length === 0) {
    return { rows: [], errors: ['CSV file is empty'] };
  }

  const headerCells = records[0].map((c) => c.trim().toLowerCase());
  const colMap = {};
  headerCells.forEach((cell, idx) => {
    const canonical = HEADER_ALIASES[cell];
    if (canonical && colMap[canonical] === undefined) {
      colMap[canonical] = idx;
    }
  });

  if (colMap.host === undefined || colMap.username === undefined || colMap.password === undefined) {
    return {
      rows: [],
      errors: [
        'CSV header must include columns: host, username (or user), password (or pass). Optional: port, become_password.',
      ],
    };
  }

  const rows = [];
  for (let i = 1; i < records.length; i += 1) {
    const rec = records[i];
    const row = {
      host: (rec[colMap.host] || '').trim(),
      username: (rec[colMap.username] || '').trim(),
      password: rec[colMap.password] || '',
      port: colMap.port !== undefined ? (rec[colMap.port] || '').trim() : '',
      become_password:
        colMap.become_password !== undefined ? (rec[colMap.become_password] || '') : '',
    };
    if (!isRowEmpty(row)) {
      rows.push(row);
    }
  }

  if (rows.length === 0) {
    return { rows: [], errors: ['CSV contains no host rows'] };
  }

  return { rows, errors: [] };
}

function hasWhitespaceOrControl(str) {
  for (let i = 0; i < str.length; i += 1) {
    const code = str.charCodeAt(i);
    if (code <= 0x20 || code === 0x7f) {
      return true;
    }
  }
  return false;
}

function hasControlChar(str) {
  for (let i = 0; i < str.length; i += 1) {
    const code = str.charCodeAt(i);
    if (code < 0x20 || code === 0x7f) {
      return true;
    }
  }
  return false;
}

/**
 * Validates rows and produces the API payload for `ephemeral_hosts`.
 */
export function validateEphemeralHosts(rows, { required = false } = {}) {
  const nonEmpty = (rows || []).filter((r) => !isRowEmpty(r));

  if (nonEmpty.length === 0) {
    if (required) {
      return {
        valid: false,
        errors: ['At least one host is required'],
        payload: [],
      };
    }
    return { valid: true, errors: [], payload: [] };
  }

  if (nonEmpty.length > MAX_EPHEMERAL_HOSTS) {
    return {
      valid: false,
      errors: [`Cannot exceed ${MAX_EPHEMERAL_HOSTS} hosts per run (got ${nonEmpty.length})`],
      payload: [],
    };
  }

  const errors = [];
  const payload = [];
  const seenHosts = new Set();

  nonEmpty.forEach((row, idx) => {
    const rowNum = idx + 1;
    const host = String(row.host || '').trim();
    const username = String(row.username || '').trim();
    const password = String(row.password || '');
    const portStr = String(row.port ?? '').trim();
    const becomePassword = String(row.become_password || '');

    if (!host) {
      errors.push(`Row ${rowNum}: host is required`);
    } else if (hasWhitespaceOrControl(host)) {
      errors.push(`Row ${rowNum} (${host}): host must not contain whitespace or control characters`);
    } else {
      const hostKey = host.toLowerCase();
      if (seenHosts.has(hostKey)) {
        errors.push(`Row ${rowNum}: duplicate host "${host}"`);
      } else {
        seenHosts.add(hostKey);
      }
    }

    if (!username) {
      errors.push(`Row ${rowNum}${host ? ` (${host})` : ''}: username is required`);
    } else if (hasControlChar(username)) {
      errors.push(`Row ${rowNum}${host ? ` (${host})` : ''}: username must not contain control characters`);
    }

    if (!password) {
      errors.push(`Row ${rowNum}${host ? ` (${host})` : ''}: password is required`);
    }

    let port;
    if (portStr !== '') {
      if (!/^\d+$/.test(portStr)) {
        errors.push(`Row ${rowNum}${host ? ` (${host})` : ''}: port must be an integer between 1 and 65535`);
      } else {
        const parsed = Number.parseInt(portStr, 10);
        if (parsed < 1 || parsed > 65535) {
          errors.push(`Row ${rowNum}${host ? ` (${host})` : ''}: port must be between 1 and 65535`);
        } else {
          port = parsed;
        }
      }
    }

    const item = {
      host,
      username,
      password,
    };
    if (port !== undefined) {
      item.port = port;
    }
    if (becomePassword !== '') {
      item.become_password = becomePassword;
    }
    payload.push(item);
  });

  return {
    valid: errors.length === 0,
    errors,
    payload: errors.length === 0 ? payload : [],
  };
}

export function buildSampleCsv() {
  return [
    'host,username,password,port,become_password',
    '10.0.0.10,ubuntu,sshPass123,22,',
    '10.0.0.11,root,rootPass456,2222,sudoPass789',
  ].join('\n');
}
