// EasyPlayer 6.2.3 先转发 error，再重建内核。此时销毁实例会中断 WASM 回退。
// 只匹配已验证会重试的错误，回退失败仍由 playFailedAndPaused 上报。
const decoderFallbackErrors = new Set([
  "mseSourceBufferError",
  "mseAddSourceBufferError",
  "mediaSourceDecoderConfigurationError",
  "mediaSourceAppendBufferError",
  "mediaSourceH265NotSupport",
  "webcodecsH265NotSupport",
  "webcodecsUnsupportedConfigurationError"
]);

export function isDecoderFallbackError(code: unknown): boolean {
  return typeof code === "string" && decoderFallbackErrors.has(code);
}
