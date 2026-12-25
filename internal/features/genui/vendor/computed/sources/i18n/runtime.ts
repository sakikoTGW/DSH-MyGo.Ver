// The native host currently renders Simplified Chinese control diagnostics.
export function t(key: string): string {
  if (key === 'computed.invalidValue') return '无效输入'
  throw new Error('Unsupported computed translation: ' + key)
}
