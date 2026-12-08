import { describe, expect, it } from 'vitest';
import { buildScanCommand, quoteCliCommandArg, validateCliCommandValue } from './cliCommand';

describe('CLI command builder quoting', () => {
  it('quotes target and output paths containing spaces as single arguments', () => {
    const command = buildScanCommand({
      target: 'C:\\Users\\Devin Wilson\\my project',
      profile: 'standard',
      failOn: 'high+',
      format: 'sarif',
      output: 'reports\\audit results.sarif',
      incremental: false,
      quiet: false,
    });

    expect(command).toContain('"C:\\Users\\Devin Wilson\\my project"');
    expect(command).toContain('--output "reports\\audit results.sarif"');
  });

  it('keeps shell metacharacters inside quoted arguments instead of making them syntax', () => {
    expect(quoteCliCommandArg("src; DROP TABLE scans; --")).toBe('"src; DROP TABLE scans; --"');
    expect(quoteCliCommandArg('src|cat')).toBe('"src|cat"');
  });

  it('leaves portable paths unquoted and quotes Windows backslash paths', () => {
    expect(quoteCliCommandArg('.')).toBe('.');
    expect(quoteCliCommandArg('src/api')).toBe('src/api');
    expect(quoteCliCommandArg('C:\\repo\\app')).toBe('"C:\\repo\\app"');
  });

  it('quotes characters that are plain text in one shell but syntax in another', () => {
    expect(quoteCliCommandArg('~/src')).toBe('"~/src"');
    expect(quoteCliCommandArg('@cache')).toBe('"@cache"');
    expect(quoteCliCommandArg('src^caret')).toBe('"src^caret"');
    expect(quoteCliCommandArg('src,test')).toBe('"src,test"');
  });
});

describe('validateCliCommandValue', () => {
  it('requires a target before copy is available', () => {
    expect(validateCliCommandValue('', 'Target path', { required: true })).toMatch(/required/);
  });

  it('rejects characters whose escaping is not portable across supported shells', () => {
    expect(validateCliCommandValue('src$(whoami)', 'Target path')).toMatch(/cannot contain/);
    expect(validateCliCommandValue('src`whoami`', 'Target path')).toMatch(/cannot contain/);
    expect(validateCliCommandValue('src"calc"', 'Target path')).toMatch(/cannot contain/);
    expect(validateCliCommandValue('src\nnext', 'Target path')).toMatch(/cannot contain/);
  });

  it('rejects a target that would be parsed as another flag', () => {
    expect(validateCliCommandValue('--format', 'Target path', { required: true })).toMatch(/cannot start with a dash/);
  });

  it('rejects a trailing backslash that would escape the closing quote in bash', () => {
    expect(validateCliCommandValue('C:\\', 'Target path')).toMatch(/cannot end in a backslash/);
  });

  it('rejects UNC-style consecutive backslashes because portable quoting cannot preserve them', () => {
    expect(validateCliCommandValue('\\\\server\\share', 'Target path')).toMatch(/consecutive backslashes/);
    expect(validateCliCommandValue('C:\\\\?\\repo', 'Output file')).toMatch(/consecutive backslashes/);
  });

  it('accepts quoted punctuation and ordinary paths', () => {
    expect(validateCliCommandValue("src; DROP TABLE scans; --", 'Target path')).toBeNull();
    expect(validateCliCommandValue('C:\\Users\\Devin Wilson\\project', 'Target path')).toBeNull();
  });
});
