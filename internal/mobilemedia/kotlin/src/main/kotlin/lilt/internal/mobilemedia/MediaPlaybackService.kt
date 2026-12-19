package lilt.internal.mobilemedia

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import android.media.MediaMetadata
import android.media.session.MediaSession
import android.media.session.PlaybackState
import android.os.Build
import android.os.IBinder
import android.util.Log
import kotlin.time.Duration
import kotlin.time.Duration.Companion.milliseconds

class MediaPlaybackService : Service() {
    private lateinit var manager: NotificationManager
    private lateinit var mediaSession: MediaSession
    private var currentInfo: Info? = null
    private var artwork: Bitmap? = null
    private var foreground = false
    private var released = false

    override fun onCreate() {
        super.onCreate()
        instance = this
        manager = getSystemService(NotificationManager::class.java)
        createChannel()
        mediaSession = MediaSession(this, "Lilt").apply {
            setFlags(
                MediaSession.FLAG_HANDLES_MEDIA_BUTTONS or
                    MediaSession.FLAG_HANDLES_TRANSPORT_CONTROLS,
            )
            launchIntent()?.let(::setSessionActivity)
            setCallback(object : MediaSession.Callback() {
                override fun onPlay() = dispatch(Command.PLAY)
                override fun onPause() = dispatch(Command.PAUSE)
                override fun onSkipToNext() = dispatch(Command.NEXT)
                override fun onSkipToPrevious() = dispatch(Command.PREVIOUS)
                override fun onSeekTo(pos: Long) = dispatch(Command.SEEK, pos.coerceAtLeast(0).milliseconds)
                override fun onStop() = dispatch(Command.PAUSE)
                override fun onCustomAction(action: String, extras: android.os.Bundle?) {
                    when (action) {
                        ACTION_SHUFFLE -> dispatch(Command.SHUFFLE)
                        ACTION_LIKE -> dispatch(Command.LIKE)
                    }
                }
            })
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_SHOW -> pendingInfo?.let(::applyInfo)
            ACTION_PLAY -> dispatch(Command.PLAY)
            ACTION_PAUSE -> {
                ensureForeground()
                dispatch(Command.PAUSE)
            }
            ACTION_NEXT -> dispatch(Command.NEXT)
            ACTION_PREVIOUS -> dispatch(Command.PREVIOUS)
            ACTION_SHUFFLE -> dispatch(Command.SHUFFLE)
            ACTION_LIKE -> dispatch(Command.LIKE)
            ACTION_CLEAR -> shutdown()
        }
        return START_NOT_STICKY
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        releaseSession()
        if (foreground) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        }
        manager.cancel(NOTIFICATION_ID)
        if (instance === this) {
            instance = null
        }
        super.onDestroy()
    }

    private fun applyInfo(info: Info) {
        currentInfo = info
        artwork = decodeArtwork(info.track.artwork)
        mediaSession.setMetadata(buildMetadata(info, artwork))
        mediaSession.setPlaybackState(buildPlaybackState(info))
        mediaSession.isActive = true
        publish(info)
    }

    private fun applyPlayback(info: Info) {
        val current = currentInfo ?: pendingInfo ?: return
        val next = current.copy(state = info.state, position = info.position)
        currentInfo = next
        mediaSession.setPlaybackState(buildPlaybackState(next))
        publish(next)
    }

    private fun publish(info: Info) {
        val notification = buildNotification(info, artwork)
        if (info.state == State.PLAYING) {
            if (!startForegroundSafely(notification)) {
                manager.notify(NOTIFICATION_ID, notification)
            }
            return
        }
        manager.notify(NOTIFICATION_ID, notification)
        if (foreground) {
            stopForeground(STOP_FOREGROUND_DETACH)
            foreground = false
        }
    }

    private fun ensureForeground() {
        val info = currentInfo ?: pendingInfo ?: return
        val image = artwork ?: decodeArtwork(info.track.artwork).also { artwork = it }
        startForegroundSafely(buildNotification(info, image))
    }

    private fun startForegroundSafely(notification: Notification): Boolean {
        return try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                startForeground(
                    NOTIFICATION_ID,
                    notification,
                    ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK,
                )
            } else {
                startForeground(NOTIFICATION_ID, notification)
            }
            foreground = true
            true
        } catch (error: Exception) {
            Log.w(TAG, "media foreground service: ${error.message}")
            false
        }
    }

    private fun dispatch(command: Command, position: Duration = Duration.ZERO) {
        if (command == Command.PLAY || command == Command.NEXT || command == Command.PREVIOUS) {
            ensureForeground()
        }
        commandHandler?.invoke(command, position)
    }

    private fun buildMetadata(info: Info, image: Bitmap?): MediaMetadata {
        val builder = MediaMetadata.Builder()
            .putString(MediaMetadata.METADATA_KEY_TITLE, info.track.title)
            .putString(MediaMetadata.METADATA_KEY_ARTIST, info.track.artist)
            .putString(MediaMetadata.METADATA_KEY_ALBUM, info.track.album)
            .putLong(MediaMetadata.METADATA_KEY_DURATION, info.track.duration.inWholeMilliseconds)
        if (image != null) {
            builder
                .putBitmap(MediaMetadata.METADATA_KEY_ART, image)
                .putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, image)
        }
        return builder.build()
    }

    private fun buildPlaybackState(info: Info): PlaybackState {
        var actions = PlaybackState.ACTION_PLAY or
            PlaybackState.ACTION_PAUSE or
            PlaybackState.ACTION_PLAY_PAUSE
        if (info.canNext) {
            actions = actions or PlaybackState.ACTION_SKIP_TO_NEXT
        }
        if (info.canPrevious) {
            actions = actions or PlaybackState.ACTION_SKIP_TO_PREVIOUS
        }
        if (info.canSeek && info.track.duration > Duration.ZERO) {
            actions = actions or PlaybackState.ACTION_SEEK_TO
        }
        val state = when (info.state) {
            State.PLAYING -> PlaybackState.STATE_PLAYING
            State.PAUSED -> PlaybackState.STATE_PAUSED
            State.STOPPED -> PlaybackState.STATE_STOPPED
        }
        val speed = if (info.state == State.PLAYING) 1f else 0f
        val builder = PlaybackState.Builder()
            .setActions(actions)
            .setState(state, info.position.inWholeMilliseconds.coerceAtLeast(0), speed)
        if (info.canShuffle) {
            builder.addCustomAction(
                PlaybackState.CustomAction.Builder(
                    ACTION_SHUFFLE,
                    if (info.shuffle) "关闭随机播放" else "随机播放",
                    if (info.shuffle) R.drawable.ic_media_shuffle_on else R.drawable.ic_media_shuffle,
                ).build(),
            )
        }
        if (info.canLike) {
            builder.addCustomAction(
                PlaybackState.CustomAction.Builder(
                    ACTION_LIKE,
                    if (info.liked) "取消喜欢" else "喜欢",
                    if (info.liked) R.drawable.ic_media_heart_fill else R.drawable.ic_media_heart,
                ).build(),
            )
        }
        return builder.build()
    }

    private fun buildNotification(info: Info, image: Bitmap?): Notification {
        val actions = mutableListOf<Notification.Action>()
        if (info.canShuffle) {
            actions += action(
                if (info.shuffle) R.drawable.ic_media_shuffle_on else R.drawable.ic_media_shuffle,
                if (info.shuffle) "关闭随机播放" else "随机播放",
                ACTION_SHUFFLE,
                REQUEST_SHUFFLE,
                foreground = true,
            )
        }
        if (info.canPrevious) {
            actions += action(
                R.drawable.ic_media_previous,
                "上一首",
                ACTION_PREVIOUS,
                REQUEST_PREVIOUS,
                foreground = true,
            )
        }
        if (info.state == State.PLAYING) {
            actions += action(
                R.drawable.ic_media_pause,
                "暂停",
                ACTION_PAUSE,
                REQUEST_TOGGLE,
                foreground = true,
            )
        } else {
            actions += action(
                R.drawable.ic_media_play,
                "播放",
                ACTION_PLAY,
                REQUEST_TOGGLE,
                foreground = true,
            )
        }
        if (info.canNext) {
            actions += action(
                R.drawable.ic_media_next,
                "下一首",
                ACTION_NEXT,
                REQUEST_NEXT,
                foreground = true,
            )
        }
        if (info.canLike) {
            actions += action(
                if (info.liked) R.drawable.ic_media_heart_fill else R.drawable.ic_media_heart,
                if (info.liked) "取消喜欢" else "喜欢",
                ACTION_LIKE,
                REQUEST_LIKE,
                foreground = true,
            )
        }
        val builder = Notification.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(info.track.title)
            .setContentText(info.track.artist.ifEmpty { info.track.album })
            .setLargeIcon(image)
            .setVisibility(Notification.VISIBILITY_PUBLIC)
            .setCategory(Notification.CATEGORY_TRANSPORT)
            .setShowWhen(false)
            .setOnlyAlertOnce(true)
            .setOngoing(info.state == State.PLAYING)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        }
        launchIntent()?.let(builder::setContentIntent)
        val style = Notification.MediaStyle().setMediaSession(mediaSession.sessionToken)
        if (actions.isNotEmpty()) {
            // MIUI's media card supports the complete five-action transport row.
            // Keep every action eligible so OEM media surfaces can render it.
            style.setShowActionsInCompactView(*actions.indices.toList().toIntArray())
            builder.setActions(*actions.toTypedArray())
        }
        return builder.setStyle(style).build()
    }

    private fun action(
        icon: Int,
        title: String,
        action: String,
        request: Int,
        foreground: Boolean,
    ): Notification.Action {
        val intent = Intent(this, MediaPlaybackService::class.java).setAction(action)
        val flags = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        val pending = if (foreground) {
            PendingIntent.getForegroundService(this, request, intent, flags)
        } else {
            PendingIntent.getService(this, request, intent, flags)
        }
        return Notification.Action.Builder(
            Icon.createWithResource(this, icon),
            title,
            pending,
        ).build()
    }

    private fun launchIntent(): PendingIntent? {
        val launch = packageManager.getLaunchIntentForPackage(packageName)
            ?.addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
            ?: return null
        return PendingIntent.getActivity(
            this,
            REQUEST_OPEN,
            launch,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
    }

    private fun createChannel() {
        if (manager.getNotificationChannel(CHANNEL_ID) != null) {
            return
        }
        val channel = NotificationChannel(
            CHANNEL_ID,
            "播放控制",
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            setShowBadge(false)
            setSound(null, null)
            enableVibration(false)
            lockscreenVisibility = Notification.VISIBILITY_PUBLIC
        }
        manager.createNotificationChannel(channel)
    }

    private fun shutdown() {
        pendingInfo = null
        currentInfo = null
        artwork = null
        manager.cancel(NOTIFICATION_ID)
        stopForeground(STOP_FOREGROUND_REMOVE)
        foreground = false
        releaseSession()
        if (instance === this) {
            instance = null
        }
        stopSelf()
    }

    private fun releaseSession() {
        if (released) {
            return
        }
        released = true
        mediaSession.isActive = false
        mediaSession.release()
    }

    private fun decodeArtwork(bytes: ByteArray): Bitmap? {
        if (bytes.isEmpty()) {
            return null
        }
        return runCatching { BitmapFactory.decodeByteArray(bytes, 0, bytes.size) }.getOrNull()
    }

    companion object {
        private const val TAG = "LiltMedia"
        private const val CHANNEL_ID = "lilt_playback"
        private const val NOTIFICATION_ID = 0x6c696c74
        private const val ACTION_SHOW = "lilt.mobilemedia.SHOW"
        private const val ACTION_PLAY = "lilt.mobilemedia.PLAY"
        private const val ACTION_PAUSE = "lilt.mobilemedia.PAUSE"
        private const val ACTION_NEXT = "lilt.mobilemedia.NEXT"
        private const val ACTION_PREVIOUS = "lilt.mobilemedia.PREVIOUS"
        private const val ACTION_SHUFFLE = "lilt.mobilemedia.SHUFFLE"
        private const val ACTION_LIKE = "lilt.mobilemedia.LIKE"
        private const val ACTION_CLEAR = "lilt.mobilemedia.CLEAR"
        private const val REQUEST_OPEN = 0
        private const val REQUEST_PREVIOUS = 1
        private const val REQUEST_TOGGLE = 2
        private const val REQUEST_NEXT = 3
        private const val REQUEST_SHUFFLE = 4
        private const val REQUEST_LIKE = 5

        private var instance: MediaPlaybackService? = null
        private var pendingInfo: Info? = null
        internal var commandHandler: ((Command, Duration) -> Unit)? = null

        fun show(context: Context, info: Info) {
            pendingInfo = info
            val service = instance
            if (service != null) {
                service.applyInfo(info)
                return
            }
            val intent = Intent(context, MediaPlaybackService::class.java).setAction(ACTION_SHOW)
            try {
                if (info.state == State.PLAYING) {
                    context.startForegroundService(intent)
                } else {
                    context.startService(intent)
                }
            } catch (error: Exception) {
                Log.w(TAG, "starting media service: ${error.message}")
            }
        }

        fun setPlayback(context: Context, state: State, position: Duration) {
            val info = pendingInfo ?: return
            val next = info.copy(state = state, position = position)
            pendingInfo = next
            val service = instance
            if (service != null) {
                service.applyPlayback(next)
            } else if (state == State.PLAYING) {
                show(context, next)
            }
        }

        fun clear(context: Context) {
            pendingInfo = null
            val service = instance
            if (service != null) {
                service.shutdown()
                return
            }
            context.getSystemService(NotificationManager::class.java).cancel(NOTIFICATION_ID)
        }
    }
}
