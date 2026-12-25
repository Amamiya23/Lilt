//go:build !(windows && (amd64 || arm64))

package audio

// Non-Windows backends call C via cCaller without entersyscall, so yielding
// before a blocking write keeps the runtime from retaking the P every 10 ms.
const outputWriteNeedsGosched = true

func promoteOutputThread() func() { return func() {} }
func promoteDecodeBurst() func()  { return func() {} }
