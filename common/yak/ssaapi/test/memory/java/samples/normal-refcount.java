package p;

import io.netty.util.ReferenceCountUtil;

class ReferenceCountErrorNegative {
    void retainThenRelease(Object value) {
        ReferenceCountUtil.retain(value);
        ReferenceCountUtil.release(value);
        ReferenceCountUtil.release(value);
    }
}
