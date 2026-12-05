export function total(xs: number[]): number {
  return xs.reduce((a, b) => a + b, 0);
}

export function sortAll(xs: number[]): number[] {
  return xs.sort((a, b) => a - b);
}

export function grid(n: number): number {
  let count = 0;
  for (let i = 0; i < n; i++) {
    for (let j = 0; j < n; j++) {
      count++;
    }
  }
  return count;
}

export function bits(n: number): number {
  let c = 0;
  for (let i = n; i > 0; i = i >> 1) {
    c++;
  }
  return c;
}
