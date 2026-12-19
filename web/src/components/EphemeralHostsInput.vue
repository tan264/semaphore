<template>
  <div class="ephemeral-hosts-input mb-4">
    <div class="d-flex align-center justify-space-between flex-wrap mb-2" style="gap: 8px;">
      <div class="d-flex align-center" style="gap: 8px;">
        <span class="subtitle-2 font-weight-medium">
          Bulk Hosts (Ephemeral)
          <span v-if="required" class="error--text">*</span>
        </span>
        <v-chip x-small color="primary" outlined>
          {{ activeHostCount }} / {{ MAX_EPHEMERAL_HOSTS }}
        </v-chip>
      </div>

      <div class="d-flex align-center flex-wrap" style="gap: 6px;">
        <input
          ref="csvInput"
          type="file"
          accept=".csv,text/csv"
          aria-label="Import CSV"
          style="display: none"
          @change="onCsvSelected"
        />
        <v-btn
          small
          outlined
          color="primary"
          :disabled="disabled"
          @click="$refs.csvInput.click()"
        >
          <v-icon left small>mdi-file-upload-outline</v-icon>
          Import CSV
        </v-btn>
        <v-btn
          small
          text
          :disabled="disabled"
          @click="downloadSampleCsv"
        >
          <v-icon left small>mdi-download-outline</v-icon>
          CSV Template
        </v-btn>
        <v-btn
          small
          outlined
          :disabled="disabled || rows.length >= MAX_EPHEMERAL_HOSTS"
          @click="addRow"
        >
          <v-icon left small>mdi-plus</v-icon>
          Add Host
        </v-btn>
        <v-btn
          small
          text
          color="error"
          :disabled="disabled || activeHostCount === 0"
          @click="clearAll"
        >
          Clear
        </v-btn>
      </div>
    </div>

    <div class="caption grey--text mb-2">
      Credentials are kept in RAM for this run only and never saved to the database.
      Leave <strong>Become Password</strong> blank to default to the SSH password.
    </div>

    <v-alert
      v-if="csvError"
      type="error"
      dense
      outlined
      dismissible
      class="mb-2"
      @input="csvError = null"
    >
      {{ csvError }}
    </v-alert>

    <div class="ephemeral-hosts-table-wrapper">
      <v-simple-table dense class="ephemeral-hosts-table">
        <thead>
          <tr>
            <th style="width: 36px;">#</th>
            <th style="min-width: 150px;">Host / IP *</th>
            <th style="min-width: 120px;">Username *</th>
            <th style="min-width: 150px;">Password *</th>
            <th style="width: 90px;">Port</th>
            <th style="min-width: 160px;">Become Password</th>
            <th style="width: 40px;"></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(row, idx) in rows" :key="idx">
            <td class="caption grey--text">{{ idx + 1 }}</td>
            <td>
              <v-text-field
                v-model="row.host"
                dense
                outlined
                hide-details
                placeholder="10.0.0.10"
                :disabled="disabled"
                @input="emitRows"
              />
            </td>
            <td>
              <v-text-field
                v-model="row.username"
                dense
                outlined
                hide-details
                placeholder="ubuntu"
                autocomplete="off"
                :disabled="disabled"
                @input="emitRows"
              />
            </td>
            <td>
              <v-text-field
                v-model="row.password"
                dense
                outlined
                hide-details
                :type="showPasswords ? 'text' : 'password'"
                placeholder="SSH password"
                autocomplete="new-password"
                :append-icon="showPasswords ? 'mdi-eye-off' : 'mdi-eye'"
                :disabled="disabled"
                @click:append="showPasswords = !showPasswords"
                @input="emitRows"
              />
            </td>
            <td>
              <v-text-field
                v-model="row.port"
                dense
                outlined
                hide-details
                placeholder="22"
                :disabled="disabled"
                @input="emitRows"
              />
            </td>
            <td>
              <v-text-field
                v-model="row.become_password"
                dense
                outlined
                hide-details
                :type="showPasswords ? 'text' : 'password'"
                placeholder="Default: SSH pass"
                autocomplete="new-password"
                :disabled="disabled"
                @input="emitRows"
              />
            </td>
            <td>
              <v-btn
                icon
                x-small
                color="error"
                :disabled="disabled"
                @click="removeRow(idx)"
                title="Remove row"
              >
                <v-icon small>mdi-delete-outline</v-icon>
              </v-btn>
            </td>
          </tr>
        </tbody>
      </v-simple-table>
    </div>
  </div>
</template>

<script>
import {
  MAX_EPHEMERAL_HOSTS,
  buildSampleCsv,
  createEmptyHostRow,
  isRowEmpty,
  parseEphemeralHostsCsv,
} from '@/lib/ephemeralHostsUtils';

export default {
  name: 'EphemeralHostsInput',

  props: {
    value: {
      type: Array,
      default: () => [createEmptyHostRow()],
    },
    required: {
      type: Boolean,
      default: false,
    },
    disabled: {
      type: Boolean,
      default: false,
    },
  },

  data() {
    return {
      MAX_EPHEMERAL_HOSTS,
      rows: this.value && this.value.length > 0 ? this.value : [createEmptyHostRow()],
      showPasswords: false,
      csvError: null,
    };
  },

  computed: {
    activeHostCount() {
      return this.rows.filter((r) => !isRowEmpty(r)).length;
    },
  },

  watch: {
    value(val) {
      if (val !== this.rows) {
        this.rows = val && val.length > 0 ? val : [createEmptyHostRow()];
      }
    },
  },

  methods: {
    emitRows() {
      this.$emit('input', this.rows);
    },

    addRow() {
      if (this.rows.length >= MAX_EPHEMERAL_HOSTS) {
        return;
      }
      this.rows.push(createEmptyHostRow());
      this.emitRows();
    },

    removeRow(idx) {
      this.rows.splice(idx, 1);
      if (this.rows.length === 0) {
        this.rows.push(createEmptyHostRow());
      }
      this.emitRows();
    },

    clearAll() {
      this.rows = [createEmptyHostRow()];
      this.csvError = null;
      this.emitRows();
    },

    onCsvSelected(event) {
      const file = event.target.files && event.target.files[0];
      // Reset input so re-importing the same file triggers change again.
      // eslint-disable-next-line no-param-reassign
      event.target.value = '';
      if (!file) return;

      const reader = new FileReader();
      reader.onload = (e) => {
        try {
          const { rows, errors } = parseEphemeralHostsCsv(e.target.result);
          if (errors.length > 0) {
            this.csvError = errors.join('; ');
            return;
          }
          if (rows.length > MAX_EPHEMERAL_HOSTS) {
            this.csvError = `CSV has ${rows.length} hosts; maximum allowed is ${MAX_EPHEMERAL_HOSTS}.`;
            return;
          }
          this.csvError = null;
          this.rows = rows;
          this.emitRows();
        } catch (err) {
          this.csvError = err.message || 'Failed to parse CSV file';
        }
      };
      reader.onerror = () => {
        this.csvError = 'Failed to read CSV file';
      };
      reader.readAsText(file);
    },

    downloadSampleCsv() {
      const blob = new Blob([buildSampleCsv()], { type: 'text/csv;charset=utf-8;' });
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.setAttribute('download', 'ephemeral_hosts_template.csv');
      document.body.appendChild(link);
      link.click();
      document.body.removeChild(link);
      URL.revokeObjectURL(url);
    },
  },
};
</script>

<style scoped>
.ephemeral-hosts-table-wrapper {
  max-height: 320px;
  overflow-y: auto;
  border: 1px solid rgba(128, 128, 128, 0.25);
  border-radius: 4px;
}

.ephemeral-hosts-table td {
  padding: 4px 6px !important;
  vertical-align: middle;
}

.ephemeral-hosts-table th {
  padding: 6px !important;
  white-space: nowrap;
}
</style>
