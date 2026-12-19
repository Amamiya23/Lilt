package lilt.internal.mobilemedia

import dev.mygo.Native
import kotlin.time.Duration

fun makeSession(): Session = AndroidSession()

private class AndroidSession : Session {
    private val context = Native.context

    override fun show(info: Info) {
        MediaPlaybackService.show(context, info)
    }

    override fun setPlayback(state: State, position: Duration) {
        MediaPlaybackService.setPlayback(context, state, position)
    }

    override fun clear() {
        MediaPlaybackService.clear(context)
    }

    override fun onCommand(fn: (Command, Duration) -> Unit) {
        MediaPlaybackService.commandHandler = fn
    }
}
