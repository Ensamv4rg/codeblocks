public class Algos {
    public long power(long x, int n) {
        if (n == 0) return 1;
        long half = power(x, n / 2);
        return n % 2 == 0 ? half * half : half * half * x;
    }

    public long karatsuba(long a, long b, int n) {
        if (n <= 1) return a * b;
        long z0 = karatsuba(a, b, n / 2);
        long z1 = karatsuba(a, b, n / 2);
        long z2 = karatsuba(a, b, n / 2);
        return z0 + z1 + z2;
    }
}
