package p;

import io.netty.util.ReferenceCountUtil;

class ReferenceCountErrorPositive {
    void releaseTwice(Object value) {
        ReferenceCountUtil.release(value);
        ReferenceCountUtil.release(value);
    }
}
