/** Summary of ping replies in ms; a negative sample is a lost packet. */
export function summarizeLatency(samples: number[]) {
  const ok = samples.filter((ms) => ms >= 0);
  const received = ok.length;
  return {
    received,
    lossPct: samples.length ? ((samples.length - received) * 100) / samples.length : 0,
    min: received ? Math.min(...ok) : 0,
    avg: received ? ok.reduce((a, b) => a + b, 0) / received : 0,
    max: received ? Math.max(...ok) : 0,
  };
}
