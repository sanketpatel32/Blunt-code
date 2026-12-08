/** Validation and quoting for the interactive CLI command builder.
 *  The command is copied into cmd, PowerShell, bash, and CI shells alike, so
 *  no single escape syntax is portable. Values with spaces or shell
 *  punctuation are double-quoted; characters whose expansion/escaping differs
 *  between those shells are rejected instead of being copied as a trap. */

const UNSAFE_COMMAND_CHARS = /["`$!%\r\n]/;
// Only characters with the same plain-word meaning in cmd, PowerShell, and
// bash stay bare. PowerShell treats @ and comma as syntax, bash expands a
// leading tilde and treats unquoted backslashes as escapes, and cmd uses
// caret as its escape character; those values are still allowed, but they must
// be quoted rather than copied bare.
const SAFE_UNQUOTED = /^[\p{L}\p{N}_./:-]+$/u;

export function validateCliCommandValue(value: string, label: string, { required = false }: { required?: boolean } = {}): string | null {
  const trimmed = value.trim();
  if (!trimmed) return required ? `${label} is required before the command can be copied.` : null;
  if (/^--?/.test(trimmed)) return `${label} cannot start with a dash; the shell would parse it as a flag.`;
  if (UNSAFE_COMMAND_CHARS.test(trimmed)) {
    return `${label} cannot contain quotes, backticks, $, !, %, or line breaks; those characters are not portable across supported shells.`;
  }
  const backslash = String.fromCharCode(92);
  if (trimmed.charAt(trimmed.length - 1) === backslash) {
    return `${label} cannot end in a backslash; use a forward slash (for example, C:/) so the quoted command means the same path in bash.`;
  }
  if (trimmed.includes(backslash + backslash)) {
    return `${label} cannot contain consecutive backslashes; there is no quoting form that preserves them in cmd, PowerShell, and bash.`;
  }
  return null;
}

export function quoteCliCommandArg(value: string): string {
  const trimmed = value.trim();
  if (!trimmed) return '';
  if (SAFE_UNQUOTED.test(trimmed) && !/^--?/.test(trimmed)) return trimmed;
  return `"${trimmed}"`;
}

export type ScanCommandParts = {
  target: string;
  profile: string;
  failOn: string;
  format: string;
  output: string;
  incremental: boolean;
  quiet: boolean;
};

export function buildScanCommand(parts: ScanCommandParts): string {
  const command = ['bluntcode scan', quoteCliCommandArg(parts.target)];
  if (parts.profile !== 'standard') command.push(`--profile ${parts.profile}`);
  if (parts.failOn !== 'none') command.push(`--fail-on ${parts.failOn}`);
  if (parts.format !== 'text') command.push(`--format ${parts.format}`);
  if (parts.output.trim()) command.push(`--output ${quoteCliCommandArg(parts.output)}`);
  if (parts.incremental) command.push('--incremental');
  if (parts.quiet) command.push('--quiet');
  return command.join(' ');
}
