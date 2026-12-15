namespace Ga.Unsafe {
    public unsafe class GaUnsafePtr {
        public static int Peek(int v) {
            int* p = &v;
            return *p;
        }

        public delegate* managed<int, int> Transform;
        public delegate* unmanaged[Cdecl]<void*, int, void> Accept;

        public static int Invoke(int value) {
            delegate*<int, int> read = &Peek;
            return read(value);
        }
    }
}
