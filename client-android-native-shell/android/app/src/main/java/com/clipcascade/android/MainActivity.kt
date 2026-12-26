package com.clipcascade.android

import android.Manifest
import android.app.Activity
import android.app.Dialog
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.res.ColorStateList
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.BitmapFactory
import android.graphics.drawable.ColorDrawable
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.Uri
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.provider.Settings
import android.text.InputType
import android.util.Log
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.Window
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.ImageButton
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.ProgressBar
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import androidx.annotation.RequiresApi
import com.google.android.material.button.MaterialButton
import com.google.android.material.card.MaterialCardView
import java.io.File
import java.math.BigInteger
import java.net.Inet4Address
import java.net.InetAddress
import java.util.ArrayDeque
import java.util.LinkedHashMap
import java.util.LinkedHashSet

class MainActivity : Activity() {

    private val tag = "ClipCascade_UI"
    private val reqPostNotifications = 1002
    private val reqWriteDownloads = 1003
    private val reqPickFile = 1004
    private val uiHandler = Handler(Looper.getMainLooper())
    private var pendingDownloadAction: (() -> Unit)? = null
    private var foregroundSyncTask: Runnable? = null

    private var nsdManager: NsdManager? = null
    private var discoveryListener: NsdManager.DiscoveryListener? = null
    private val discoveredServers = LinkedHashSet<String>()
    private val discoveredServiceUrls = LinkedHashMap<String, String>()
    private val pendingServiceResolutions = ArrayDeque<NsdServiceInfo>()
    private val serviceResolutionCleanup = LinkedHashMap<String, () -> Unit>()
    private var discoveryGeneration = 0
    private var discoveryRunning = false
    private var discoveryRestartPending = false
    private var discoveryUiScanning = false
    private var discoveryRound = 0
    private var discoveryBatchActive = false
    private var discoveryStopRequested = false
    private var discoveryStopFailed = false
    private var discoveryNetworkFingerprint: String? = null
    private var resolveInFlight = false
    private var activityResumed = false
    private var connectivityManager: ConnectivityManager? = null
    private var connectivityCallback: ConnectivityManager.NetworkCallback? = null
    private var activeNetwork: Network? = null
    private var activeNetworkFingerprint = ""
    private var discoveryRestartTask: Runnable? = null
    private var discoveryUiTimeoutTask: Runnable? = null

    private lateinit var serverAddressInput: EditText
    private lateinit var discoverButton: MaterialButton
    private lateinit var discoveryStatusText: TextView
    private lateinit var clipboardList: LinearLayout
    private lateinit var deferredFileListView: LinearLayout
    private lateinit var clipboardTabButton: MaterialButton
    private lateinit var filesTabButton: MaterialButton
    private lateinit var statusValueText: TextView
    private lateinit var statusDetailText: TextView
    private lateinit var statusTimeText: TextView
    private lateinit var deviceCountText: TextView
    private lateinit var lastEventText: TextView
    private lateinit var overlayPermissionRow: PermissionRow
    private lateinit var accessibilityPermissionRow: PermissionRow
    private lateinit var batteryPermissionRow: PermissionRow
    private var historyItems: List<ClipboardHistoryItem> = emptyList()
    private var deferredFileItems: List<DeferredFileItem> = emptyList()
    private var activeHistoryTab: HistoryTab = HistoryTab.CLIPBOARD
    private var deferredRefreshTask: Runnable? = null
    private val deferredDownloadListener: () -> Unit = {
        uiHandler.post {
            if (activityResumed) showDeferredDownloadUpdates()
        }
    }
    private val apiSessionManager by lazy {
        ApiSessionManager(
            context = applicationContext,
            normalizeServerUrl = { normalizeServerUrl(it) },
            login = { serverURL, username, password -> loginForApi(serverURL, username, password) }
        )
    }
    @Volatile
    private var deferredRefreshInFlight = false
    @Volatile
    private var deviceRefreshInFlight = false
    private val statusReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            when (intent?.action) {
                ClipCascadeBackgroundService.ACTION_STATUS_CHANGED -> {
                    refreshConnectionStatus()
                    refreshDeviceStatusFromPrefs()
                }
                ClipCascadeBackgroundService.ACTION_HISTORY_CHANGED -> {
                    refreshHistoryList()
                    refreshConnectionStatus()
                }
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP) {
            window.statusBarColor = color(R.color.cc_background)
            window.navigationBarColor = color(R.color.cc_background)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            val nightMode = resources.configuration.uiMode and android.content.res.Configuration.UI_MODE_NIGHT_MASK
            if (nightMode != android.content.res.Configuration.UI_MODE_NIGHT_YES) {
                window.decorView.systemUiVisibility = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR
            }
        }

        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)

        val root = ScrollView(this).apply {
            setBackgroundColor(color(R.color.cc_background))
            isFillViewport = true
        }
        val layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(20), dp(28), dp(20), dp(28))
            root.addView(
                this,
                ViewGroup.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.WRAP_CONTENT
                )
            )
        }

        val titleText = TextView(this).apply {
            text = "ClipCascade"
            textSize = 26f
            setTextColor(color(R.color.cc_text_primary))
            typeface = android.graphics.Typeface.DEFAULT_BOLD
        }
        val subtitleText = TextView(this).apply {
            text = "端到端加密 · 跨设备剪贴板同步 · v${appVersionName(this@MainActivity)}"
            textSize = 13.5f
            setTextColor(color(R.color.cc_text_secondary))
            setPadding(0, dp(3), 0, dp(16))
        }

        serverAddressInput = EditText(this).apply {
            hint = "服务器地址，例如 http://192.168.1.8:5008"
            setText(normalizeServerUrl(prefs.getString("ServerURL", "") ?: ""))
            setSingleLine(true)
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            styleInputField(this)
            layoutParams = LinearLayout.LayoutParams(0, dp(44), 1f)
        }
        discoverButton = MaterialButton(this).apply {
            text = "发现"
            minWidth = dp(68)
            styleTonalButton(this)
            setOnClickListener {
                if (synchronized(discoveredServers) { discoveredServers.isNotEmpty() }) {
                    showDiscoveredServersMenu(this, serverAddressInput)
                } else {
                    restartServerDiscovery(this)
                }
            }
            setOnLongClickListener {
                restartServerDiscovery(this)
                true
            }
        }
        discoveryStatusText = TextView(this).apply {
            textSize = 12f
            setTextColor(color(R.color.cc_text_secondary))
        }
        val serverRow = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            addView(serverAddressInput)
            addView(discoverButton, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, dp(44)).apply {
                marginStart = dp(8)
            })
        }

        val userInput = EditText(this).apply {
            hint = "用户名"
            setText(prefs.getString("Username", "") ?: "")
            setSingleLine(true)
            styleInputField(this)
        }
        val passInput = EditText(this).apply {
            hint = "密码"
            setText(prefs.getString("Password", "") ?: "")
            setSingleLine(true)
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
            styleInputField(this)
        }
        val e2eeCheck = CheckBox(this).apply {
            text = "启用端到端加密 (E2EE)"
            isChecked = prefs.getBoolean("E2EE", true)
            textSize = 13.5f
            setTextColor(color(R.color.cc_text_primary))
            buttonTintList = ColorStateList.valueOf(color(R.color.cc_primary))
        }

        val btnSaveCfg = MaterialButton(this).apply {
            text = "保存配置"
            styleTonalButton(this)
            setOnClickListener {
                val changed = saveConfig(prefs, serverAddressInput, userInput, passInput, e2eeCheck)
                val configured = hasSavedCredentials(prefs)
                val status = prefs.getString("ConnectionStatus", "disconnected") ?: "disconnected"
                if (configured && (changed || status != "connected")) {
                    Toast.makeText(this@MainActivity, "配置已保存，正在重连服务", Toast.LENGTH_SHORT).show()
                    restartCoreService()
                } else {
                    Toast.makeText(this@MainActivity, "配置已保存", Toast.LENGTH_SHORT).show()
                }
            }
        }

        val btnStartSvc = MaterialButton(this).apply {
            text = "重连同步服务"
            stylePrimaryButton(this)
            setOnClickListener {
                saveConfig(prefs, serverAddressInput, userInput, passInput, e2eeCheck)
                restartCoreService()
            }
        }

        statusValueText = TextView(this).apply {
            textSize = 22f
            typeface = android.graphics.Typeface.DEFAULT_BOLD
            setTextColor(color(R.color.cc_warning))
        }
        statusDetailText = TextView(this).apply {
            textSize = 13f
            setTextColor(color(R.color.cc_text_primary))
            setPadding(0, dp(6), 0, 0)
        }
        statusTimeText = TextView(this).apply {
            textSize = 12f
            setTextColor(color(R.color.cc_text_secondary))
            setPadding(0, dp(4), 0, 0)
        }
        deviceCountText = TextView(this).apply {
            text = "在线设备：暂无"
            textSize = 12f
            setTextColor(color(R.color.cc_text_secondary))
            setPadding(0, dp(4), 0, 0)
        }
        lastEventText = TextView(this).apply {
            textSize = 12f
            setTextColor(color(R.color.cc_text_secondary))
            setPadding(0, dp(8), 0, 0)
        }

        overlayPermissionRow = permissionButton("悬浮窗权限", "用于兼容部分后台剪贴板读取场景") {
            requestOverlayPermission()
        }
        accessibilityPermissionRow = permissionButton("无障碍服务", "监听复制事件，国产 ROM 需允许后台运行") {
            startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
        }
        batteryPermissionRow = batteryPermissionButton()

        val btnRefreshHistory = MaterialButton(this).apply {
            text = "刷新"
            minWidth = dp(58)
            styleTonalButton(this)
            setOnClickListener {
                if (activeHistoryTab == HistoryTab.FILES) {
                    refreshDeferredFiles()
                } else {
                    refreshHistoryList()
                }
                refreshDeviceStatus()
            }
        }
        val btnClearHistory = MaterialButton(this).apply {
            text = "清空"
            minWidth = dp(58)
            styleTonalButton(this)
            setOnClickListener {
                if (activeHistoryTab == HistoryTab.CLIPBOARD) {
                    ClipboardHistoryStore.clear(this@MainActivity)
                    refreshHistoryList()
                } else {
                    Toast.makeText(this@MainActivity, "大文件记录由服务端管理，可在网页端删除", Toast.LENGTH_SHORT).show()
                }
            }
        }

        clipboardTabButton = MaterialButton(this).apply {
            text = "剪贴板"
            cornerRadius = dp(8)
            insetTop = 0
            insetBottom = 0
            stateListAnimator = null
            elevation = 0f
            translationZ = 0f
            setOnClickListener { setHistoryTab(HistoryTab.CLIPBOARD) }
        }
        filesTabButton = MaterialButton(this).apply {
            text = "大文件"
            cornerRadius = dp(8)
            insetTop = 0
            insetBottom = 0
            stateListAnimator = null
            elevation = 0f
            translationZ = 0f
            setOnClickListener { setHistoryTab(HistoryTab.FILES) }
        }
        val historyActionHeader = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            addView(TextView(this@MainActivity).apply {
                text = "同步历史"
                textSize = 17f
                typeface = android.graphics.Typeface.DEFAULT_BOLD
                setTextColor(color(R.color.cc_text_primary))
            }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            addView(btnRefreshHistory, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, dp(36)))
            addView(btnClearHistory, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, dp(36)).apply {
                marginStart = dp(8)
            })
        }
        val historyTabRow = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            background = android.graphics.drawable.GradientDrawable().apply {
                cornerRadius = dp(10).toFloat()
                setColor(color(R.color.cc_surface_variant))
            }
            setPadding(dp(4), dp(4), dp(4), dp(4))
            addView(clipboardTabButton, LinearLayout.LayoutParams(0, dp(36), 1f))
            addView(filesTabButton, LinearLayout.LayoutParams(0, dp(36), 1f).apply {
                marginStart = dp(4)
            })
        }

        clipboardList = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
        }
        deferredFileListView = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
        }

        val btnManualSyncClipboard = MaterialButton(this).apply {
            text = "发送剪贴板"
            stylePrimaryButton(this)
            setOnClickListener {
                sendServiceAction(ClipCascadeBackgroundService.ACTION_MANUAL_SYNC_CLIPBOARD)
            }
        }
        val btnSendFile = MaterialButton(this).apply {
            text = "发文件 / 图片"
            styleTonalButton(this)
            setOnClickListener {
                openFilePickerForSend()
            }
        }
        val quickActionRow = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            addView(btnManualSyncClipboard, LinearLayout.LayoutParams(0, dp(40), 1f))
            addView(btnSendFile, LinearLayout.LayoutParams(0, dp(40), 1f).apply {
                marginStart = dp(10)
            })
        }

        layout.addView(titleText)
        layout.addView(subtitleText)
        layout.addView(card("实时状态", "连接节点与最近一次同步动态").apply {
            addView(statusValueText)
            addView(statusDetailText)
            addView(statusTimeText)
            addView(deviceCountText)
            addView(lastEventText)
            addView(quickActionRow, blockParams(top = 12))
        }, blockParams())
        // First-principles: put clipboard history & large files directly below status for 1-thumb daily access
        layout.addView(card("", "剪贴板和大文件分开查看", showHeader = false).apply {
            addView(historyActionHeader)
            addView(historyTabRow, blockParams(top = 10))
            addView(clipboardList, blockParams(top = 10))
            addView(deferredFileListView, blockParams(top = 10))
        }, blockParams(top = 14))
        layout.addView(card("服务端连接", "填写地址与账号，或点「发现」自动搜索局域网服务端").apply {
            addView(serverRow)
            addView(discoveryStatusText, blockParams(top = 4))
            addView(userInput, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(44)).apply { topMargin = dp(10) })
            addView(passInput, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(44)).apply { topMargin = dp(10) })
            addView(e2eeCheck, blockParams(top = 8))
            addView(LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.HORIZONTAL
                addView(btnSaveCfg, LinearLayout.LayoutParams(0, dp(44), 1f))
                addView(btnStartSvc, LinearLayout.LayoutParams(0, dp(44), 1f).apply {
                    marginStart = dp(10)
                })
            }, blockParams(top = 12))
        }, blockParams(top = 14))
        layout.addView(card("后台保活与权限", "确保息屏与切换应用后剪贴板依然稳定同步").apply {
            addView(overlayPermissionRow.root)
            addView(accessibilityPermissionRow.root, blockParams(top = 10))
            addView(batteryPermissionRow.root, blockParams(top = 10))
        }, blockParams(top = 14))

        setContentView(root)

        refreshConnectionStatus()
        refreshPermissionStatus()
        refreshHistoryList()
        updateFileList()
        setHistoryTab(HistoryTab.CLIPBOARD)

        ensureNotificationPermissionIfNeeded()
        if ((prefs.getString("ServerURL", "") ?: "").isNotBlank()
            && (prefs.getString("Username", "") ?: "").isNotBlank()
            && (prefs.getString("Password", "") ?: "").isNotBlank()
        ) {
            startCoreService()
        }
    }

    override fun onNewIntent(intent: Intent?) {
        super.onNewIntent(intent)
        setIntent(intent)
    }

    @Suppress("DEPRECATION")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != reqPickFile || resultCode != RESULT_OK) {
            return
        }
        val uri = data?.data ?: return
        val mimeType = contentResolver.getType(uri)?.takeIf { it.isNotBlank() } ?: "*/*"
        val shareIntent = Intent(this, ShareActivity::class.java).apply {
            action = Intent.ACTION_SEND
            type = mimeType
            putExtra(Intent.EXTRA_STREAM, uri)
            clipData = ClipData.newRawUri("ClipCascade file", uri)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        startActivity(shareIntent)
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        foregroundSyncTask?.let(uiHandler::removeCallbacks)
        foregroundSyncTask = null
        if (!hasFocus || !activityResumed) return
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        if (!hasSavedCredentials(prefs)) return
        // 前台窗口原生拥有剪贴板读取权限，切回应用时自动补同步在第三方 App（如快手）复制的新内容。
        val task = Runnable {
            foregroundSyncTask = null
            if (activityResumed) {
                refreshHistoryList()
                if (activeHistoryTab == HistoryTab.FILES) {
                    refreshDeferredFiles()
                }
                sendServiceAction(ClipCascadeBackgroundService.ACTION_SYNC_FOREGROUND_CLIPBOARD)
            }
        }
        foregroundSyncTask = task
        uiHandler.postDelayed(task, 150L)
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray
    ) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != reqWriteDownloads) {
            return
        }
        val action = pendingDownloadAction
        pendingDownloadAction = null
        if (grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED) {
            action?.invoke()
        } else {
            Toast.makeText(this, "需要存储权限才能保存到 Download", Toast.LENGTH_LONG).show()
        }
    }

    override fun onResume() {
        super.onResume()
        activityResumed = true
        deferredDownloads.addListener(deferredDownloadListener)
        showDeferredDownloadUpdates()
        ContextCompat.registerReceiver(
            this,
            statusReceiver,
            IntentFilter().apply {
                addAction(ClipCascadeBackgroundService.ACTION_STATUS_CHANGED)
                addAction(ClipCascadeBackgroundService.ACTION_HISTORY_CHANGED)
            },
            ContextCompat.RECEIVER_NOT_EXPORTED
        )
        refreshConnectionStatus()
        refreshHistoryList()
        refreshPermissionStatus()
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        if (hasSavedCredentials(prefs)) {
            sendServiceAction(ClipCascadeBackgroundService.ACTION_ENSURE_CONNECTED)
        }
        refreshDeviceStatus()
        startDeferredRefreshLoop()
        registerConnectivityMonitoring()
    }

    override fun onPause() {
        activityResumed = false
        foregroundSyncTask?.let(uiHandler::removeCallbacks)
        foregroundSyncTask = null
        deferredDownloads.removeListener(deferredDownloadListener)
        unregisterConnectivityMonitoring()
        cancelDiscoveryCallbacks()
        stopServerDiscovery()
        stopDeferredRefreshLoop()
        try {
            unregisterReceiver(statusReceiver)
        } catch (_: Exception) {
        }
        super.onPause()
    }

    override fun onDestroy() {
        cancelDiscoveryCallbacks()
        stopServerDiscovery()
        stopDeferredRefreshLoop()
        super.onDestroy()
    }

    private fun saveConfig(
        prefs: android.content.SharedPreferences,
        serverInput: EditText,
        userInput: EditText,
        passInput: EditText,
        e2eeCheck: CheckBox
    ): Boolean {
        val normalizedServerURL = normalizeServerUrl(serverInput.text?.toString() ?: "")
        val newUsername = userInput.text?.toString()?.trim() ?: ""
        val newPassword = passInput.text?.toString() ?: ""
        val newE2EE = e2eeCheck.isChecked
        val changed = normalizedServerURL != (prefs.getString("ServerURL", "") ?: "") ||
            newUsername != (prefs.getString("Username", "") ?: "") ||
            newPassword != (prefs.getString("Password", "") ?: "") ||
            newE2EE != prefs.getBoolean("E2EE", true)
        serverInput.setText(normalizedServerURL)
        prefs.edit()
            .putString("ServerURL", normalizedServerURL)
            .putString("Username", newUsername)
            .putString("Password", newPassword)
            .putBoolean("E2EE", newE2EE)
            .apply()
        return changed
    }

    private fun hasSavedCredentials(prefs: android.content.SharedPreferences): Boolean {
        return (prefs.getString("ServerURL", "") ?: "").isNotBlank() &&
            (prefs.getString("Username", "") ?: "").isNotBlank() &&
            (prefs.getString("Password", "") ?: "").isNotBlank()
    }

    private fun sendServiceAction(action: String) {
        val intent = Intent(this, ClipCascadeBackgroundService::class.java).apply {
            this.action = action
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(intent)
        } else {
            startService(intent)
        }
    }

    @Suppress("DEPRECATION")
    private fun openFilePickerForSend() {
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        if (!hasSavedCredentials(prefs)) {
            Toast.makeText(this, "请先填写并保存服务器配置", Toast.LENGTH_SHORT).show()
            return
        }
        val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
            addCategory(Intent.CATEGORY_OPENABLE)
            type = "*/*"
        }
        try {
            startActivityForResult(intent, reqPickFile)
        } catch (e: Exception) {
            Log.w(tag, "无法打开文件选择器", e)
            Toast.makeText(this, "无法打开系统文件选择器", Toast.LENGTH_SHORT).show()
        }
    }
    private fun startCoreService(
        sharedText: String? = null,
        sharedImageBase64: String? = null,
        sharedFileOffer: String? = null,
        showToast: Boolean = true
    ) {
        val intent = Intent(this, ClipCascadeBackgroundService::class.java).apply {
            if (!sharedText.isNullOrBlank()) {
                action = ClipCascadeBackgroundService.ACTION_SEND_SHARED_TEXT
                putExtra(ClipCascadeBackgroundService.EXTRA_SHARED_TEXT, sharedText)
            } else if (!sharedImageBase64.isNullOrBlank()) {
                action = ClipCascadeBackgroundService.ACTION_SEND_SHARED_IMAGE
                putExtra(ClipCascadeBackgroundService.EXTRA_SHARED_IMAGE, sharedImageBase64)
            } else if (!sharedFileOffer.isNullOrBlank()) {
                action = ClipCascadeBackgroundService.ACTION_SEND_SHARED_FILE_OFFER
                putExtra(ClipCascadeBackgroundService.EXTRA_SHARED_FILE_OFFER, sharedFileOffer)
            }
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(intent)
        } else {
            startService(intent)
        }
        if (showToast) {
            Toast.makeText(this, "服务已启动，请检查通知栏", Toast.LENGTH_SHORT).show()
        }
    }

    private fun restartCoreService() {
        setStatusViews("reconnecting", "正在重连同步服务...", System.currentTimeMillis())
        stopService(Intent(this, ClipCascadeBackgroundService::class.java))
        uiHandler.postDelayed({
            startCoreService(showToast = false)
            Toast.makeText(this, "同步服务已重连", Toast.LENGTH_SHORT).show()
        }, 350L)
    }

    private fun requestDeviceStatusRefresh() {
        val intent = Intent(this, ClipCascadeBackgroundService::class.java).apply {
            action = ClipCascadeBackgroundService.ACTION_REFRESH_DEVICE_COUNTS
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(intent)
        } else {
            startService(intent)
        }
        uiHandler.postDelayed({ refreshDeviceStatusFromPrefs() }, 500L)
        uiHandler.postDelayed({ refreshDeviceStatusFromPrefs() }, 1800L)
    }

    private fun refreshConnectionStatus() {
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        setStatusViews(
            prefs.getString("ConnectionStatus", "disconnected") ?: "disconnected",
            prefs.getString("ConnectionDetail", "尚未连接") ?: "尚未连接",
            prefs.getLong("ConnectionUpdatedAt", 0L)
        )
        val latest = ClipboardHistoryStore.list(this, limit = 1).firstOrNull()
        lastEventText.text = if (latest == null) {
            "最近事件：暂无同步记录"
        } else {
            val direction = if (latest.direction == "received") "接收" else "发送"
            "最近事件：$direction ${formatTime(latest.timestamp)}"
        }
        refreshDeviceStatusFromPrefs()
    }

    private fun setStatusViews(status: String, detail: String, timestamp: Long) {
        statusValueText.text = when (status) {
            "connected" -> "已连接"
            "connecting" -> "连接中"
            "reconnecting" -> "重连中"
            "error" -> "连接失败"
            else -> "未连接"
        }
        statusValueText.setTextColor(when (status) {
            "connected" -> color(R.color.cc_success)
            "connecting", "reconnecting" -> color(R.color.cc_warning)
            "error" -> color(android.R.color.holo_red_dark)
            else -> color(R.color.cc_text_secondary)
        })
        statusDetailText.text = detail
        statusTimeText.text = if (timestamp > 0L) {
            "更新时间：${formatTime(timestamp)}"
        } else {
            "更新时间：暂无"
        }
    }

    private fun refreshDeviceStatus() {
        if (deviceRefreshInFlight) {
            return
        }
        refreshDeviceStatusFromPrefs()
        requestDeviceStatusRefresh()
        deviceRefreshInFlight = true
        uiHandler.postDelayed({
            deviceRefreshInFlight = false
            refreshDeviceStatusFromPrefs()
        }, 2200L)
    }

    private fun refreshDeviceStatusFromPrefs() {
        if (!::deviceCountText.isInitialized) {
            return
        }
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        val updatedAt = prefs.getLong("DeviceCountsUpdatedAt", 0L)
        if (updatedAt <= 0L) {
            return
        }
        val onlineDevices = prefs.getInt("OnlineDevices", 0)
        val syncTargets = prefs.getInt("SyncTargets", 0)
        deviceCountText.text = "在线设备：$onlineDevices 台；本次复制会同步给 $syncTargets 台"
    }

    private fun requestOverlayPermission() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            if (!Settings.canDrawOverlays(this)) {
                Log.i(tag, "申请悬浮窗权限...")
                val intent = Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION).apply {
                    data = Uri.parse("package:$packageName")
                }
                startActivity(intent)
            } else {
                Toast.makeText(this, "已拥有悬浮窗权限", Toast.LENGTH_SHORT).show()
                refreshPermissionStatus()
            }
        }
    }

    private fun requestVendorBatterySettings() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
                data = Uri.parse("package:$packageName")
            }
            if (openIntent(intent)) {
                return
            }
        }
        Toast.makeText(this, "无法打开单应用省电策略，请使用系统底层入口", Toast.LENGTH_LONG).show()
    }

    private fun requestSystemBatterySettings() {
        if (openIntent(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))) {
            return
        }
        Toast.makeText(this, "无法打开系统电池优化设置", Toast.LENGTH_SHORT).show()
    }

    private fun openIntent(intent: Intent?): Boolean {
        if (intent == null) {
            return false
        }
        return try {
            startActivity(intent)
            true
        } catch (e: Exception) {
            Log.d(tag, "无法打开设置页: ${intent.action ?: intent.component}", e)
            false
        }
    }

    private fun refreshPermissionStatus() {
        if (!::overlayPermissionRow.isInitialized) {
            return
        }
        val overlayGranted = Build.VERSION.SDK_INT < Build.VERSION_CODES.M || Settings.canDrawOverlays(this)
        applyPermissionState(
            overlayPermissionRow,
            overlayGranted,
            if (overlayGranted) "已授权，可使用悬浮窗辅助读取剪贴板" else "未授权，后台读取剪贴板可能不可用"
        )

        val accessibilityEnabled = isAccessibilityServiceEnabled()
        val accessibilityRunning = accessibilityEnabled && ClipCascadeAccessibilityService.isServiceBound
        if (accessibilityRunning) {
            applyPermissionState(
                accessibilityPermissionRow,
                true,
                "已开启且运行中（ClipCascade Listener）"
            )
        } else if (accessibilityEnabled) {
            applyPermissionState(
                accessibilityPermissionRow,
                false,
                "系统开关已开但服务未生效（重装后常见），请关闭再重开",
                buttonLabel = "去修复"
            )
        } else {
            applyPermissionState(
                accessibilityPermissionRow,
                false,
                "未开启，无法稳定监听后台复制事件"
            )
        }

        val standardIgnored = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            val powerManager = getSystemService(Context.POWER_SERVICE) as PowerManager
            powerManager.isIgnoringBatteryOptimizations(packageName)
        } else {
            true
        }
        batteryPermissionRow.statusText.text = if (standardIgnored) {
            "Android 标准电池优化已忽略；厂商后台策略仍需手动确认"
        } else {
            "建议进入系统页设为无限制/允许后台运行"
        }
        batteryPermissionRow.statusText.setTextColor(if (standardIgnored) color(R.color.cc_success) else color(R.color.cc_warning))
    }

    private fun applyPermissionState(
        row: PermissionRow,
        granted: Boolean,
        status: String,
        buttonLabel: String? = null
    ) {
        row.statusText.text = status
        row.statusText.setTextColor(if (granted) color(R.color.cc_success) else color(R.color.cc_warning))
        row.actionButton.text = buttonLabel ?: if (granted) "已开启" else "去设置"
        row.actionButton.isEnabled = !granted
        row.actionButton.alpha = if (granted) 0.65f else 1f
        row.actionButton.setTextColor(color(if (granted) R.color.cc_success else R.color.cc_text_primary))
    }

    private fun isAccessibilityServiceEnabled(): Boolean {
        val enabled = Settings.Secure.getInt(
            contentResolver,
            Settings.Secure.ACCESSIBILITY_ENABLED,
            0
        ) == 1
        if (!enabled) {
            return false
        }
        val expectedSuffix = "/${ClipCascadeAccessibilityService::class.java.name}"
        val enabledServices = Settings.Secure.getString(
            contentResolver,
            Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES
        ) ?: return false
        return enabledServices.split(':').any { service ->
            service.equals("$packageName$expectedSuffix", ignoreCase = true) ||
            service.endsWith(expectedSuffix, ignoreCase = true)
        }
    }

    private fun ensureNotificationPermissionIfNeeded() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            return
        }
        val granted = ContextCompat.checkSelfPermission(
            this,
            Manifest.permission.POST_NOTIFICATIONS
        ) == PackageManager.PERMISSION_GRANTED
        if (!granted) {
            ActivityCompat.requestPermissions(
                this,
                arrayOf(Manifest.permission.POST_NOTIFICATIONS),
                reqPostNotifications
            )
        }
    }

    private fun registerConnectivityMonitoring() {
        if (connectivityCallback != null) return
        val manager = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: run {
            restartServerDiscovery(discoverButton)
            return
        }
        connectivityManager = manager
        activeNetwork = manager.activeNetwork
        activeNetworkFingerprint = networkFingerprint(
            activeNetwork,
            activeNetwork?.let(manager::getLinkProperties)
        )

        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                val properties = manager.getLinkProperties(network)
                uiHandler.post { handleNetworkChanged(network, properties) }
            }

            override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
                uiHandler.post { handleNetworkChanged(network, linkProperties) }
            }

            override fun onLost(network: Network) {
                uiHandler.post {
                    if (network == activeNetwork) {
                        activeNetwork = manager.activeNetwork
                        activeNetworkFingerprint = networkFingerprint(
                            activeNetwork,
                            activeNetwork?.let(manager::getLinkProperties)
                        )
                        if (activityResumed && discoveryNetworkFingerprint != activeNetworkFingerprint) {
                            discoveryNetworkFingerprint = activeNetworkFingerprint
                            scheduleDiscoveryRestart()
                        }
                    }
                }
            }
        }
        connectivityCallback = callback
        try {
            manager.registerDefaultNetworkCallback(callback)
        } catch (e: Exception) {
            connectivityCallback = null
            Log.w(tag, "无法监听网络变化，局域网发现仍可手动刷新", e)
        }
        if (discoveryNetworkFingerprint != activeNetworkFingerprint) {
            discoveryNetworkFingerprint = activeNetworkFingerprint
            scheduleDiscoveryRestart(delayMillis = 0L)
        }
    }

    private fun unregisterConnectivityMonitoring() {
        val manager = connectivityManager
        val callback = connectivityCallback
        if (manager != null && callback != null) {
            try {
                manager.unregisterNetworkCallback(callback)
            } catch (_: Exception) {
            }
        }
        connectivityCallback = null
        discoveryRestartTask?.let(uiHandler::removeCallbacks)
        discoveryRestartTask = null
    }

    private fun handleNetworkChanged(network: Network, linkProperties: LinkProperties?) {
        if (!activityResumed) return
        val fingerprint = networkFingerprint(network, linkProperties)
        if (network == activeNetwork && fingerprint == activeNetworkFingerprint) return
        activeNetwork = network
        activeNetworkFingerprint = fingerprint
        discoveryNetworkFingerprint = fingerprint
        Log.i(tag, "局域网地址发生变化，重新发现服务: $fingerprint")
        scheduleDiscoveryRestart()
    }

    private fun networkFingerprint(network: Network?, linkProperties: LinkProperties?): String {
        if (network == null) return ""
        val addresses = linkProperties?.linkAddresses
            ?.map { it.address.hostAddress.orEmpty() }
            ?.sorted()
            ?.joinToString(",")
            .orEmpty()
        return "${network}|${linkProperties?.interfaceName.orEmpty()}|$addresses"
    }

    private fun scheduleDiscoveryRestart(delayMillis: Long = 500L) {
        discoveryRestartTask?.let(uiHandler::removeCallbacks)
        val task = Runnable {
            discoveryRestartTask = null
            if (activityResumed) {
                restartServerDiscovery(discoverButton, networkChanged = true)
            }
        }
        discoveryRestartTask = task
        uiHandler.postDelayed(task, delayMillis)
    }

    private fun restartServerDiscovery(
        discoverMenuBtn: Button,
        networkChanged: Boolean = false
    ) {
        if (!activityResumed) return
        if (discoveryStopFailed) {
            discoveryStatusText.text = "搜索停止失败，请稍后重试"
            stopServerDiscovery()
            return
        }
        // 连续点击不能重新计时；真实网络变化才替换正在运行的一批搜索。
        if (!networkChanged && (discoveryUiScanning || discoveryStopRequested)) return
        cancelDiscoveryCallbacks()
        discoveryRound = 0
        discoveryBatchActive = true
        synchronized(discoveredServers) {
            discoveredServers.clear()
            discoveredServiceUrls.clear()
        }
        updateDiscoverButton(discoverMenuBtn)
        if (discoveryListener != null) {
            stopServerDiscovery(restartAfterStop = true)
            return
        }
        startNextDiscoveryRound(discoverMenuBtn)
    }

    private fun startNextDiscoveryRound(discoverMenuBtn: Button) {
        if (!activityResumed || !discoveryBatchActive || discoveryListener != null || discoveryStopFailed || discoveryRound >= 3) return
        discoveryRound++
        discoveryGeneration++
        discoveryUiScanning = true
        discoveryStatusText.text = "正在搜索局域网服务（第 $discoveryRound/3 轮）"
        updateDiscoverButton(discoverMenuBtn)
        scheduleDiscoveryTimeout(discoverMenuBtn, discoveryGeneration)
        Log.i(tag, "mDNS round $discoveryRound/3 started, generation=$discoveryGeneration")
        startServerDiscovery(discoverMenuBtn, discoveryGeneration)
    }

    private fun continueDiscoveryBatch() {
        if (!activityResumed || !discoveryBatchActive || discoveryStopFailed) return
        val count = synchronized(discoveredServers) { discoveredServers.size }
        if (count > 0) {
            discoveryBatchActive = false
            discoveryStatusText.text = "发现 $count 个服务，点击“发现”选择"
            return
        }
        if (discoveryRound >= 3) {
            discoveryBatchActive = false
            discoveryStatusText.text = "未发现服务，点击“发现”重试"
            Log.i(tag, "mDNS batch exhausted; no discovery retry scheduled")
            return
        }
        val delay = if (discoveryRound == 1) 10_000L else 30_000L
        discoveryStatusText.text = "暂未发现服务，${delay / 1000} 秒后进行第 ${discoveryRound + 1}/3 轮搜索"
        val generation = discoveryGeneration
        val task = Runnable {
            discoveryRestartTask = null
            if (activityResumed && generation == discoveryGeneration) {
                startNextDiscoveryRound(discoverButton)
            }
        }
        discoveryRestartTask?.let(uiHandler::removeCallbacks)
        discoveryRestartTask = task
        uiHandler.postDelayed(task, delay)
    }

    private fun startServerDiscovery(discoverMenuBtn: Button, generation: Int) {
        if (!activityResumed || generation != discoveryGeneration) return
        val manager = (getSystemService(Context.NSD_SERVICE) as? NsdManager) ?: run {
            discoveryUiScanning = false
            discoveryUiTimeoutTask?.let(uiHandler::removeCallbacks)
            discoveryUiTimeoutTask = null
            updateDiscoverButton(discoverMenuBtn)
            continueDiscoveryBatch()
            return
        }
        nsdManager = manager

        val listener = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(serviceType: String) {
                uiHandler.post {
                    if (generation != discoveryGeneration) return@post
                    discoveryRunning = true
                    Log.i(tag, "mDNS discovery started: $serviceType")
                }
            }

            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                uiHandler.post { handleStartDiscoveryFailed(errorCode) }
            }

            private fun handleStartDiscoveryFailed(errorCode: Int) {
                Log.w(tag, "mDNS discovery failed to start: $errorCode")
                if (generation != discoveryGeneration) return
                discoveryListener = null
                discoveryRunning = false
                discoveryUiScanning = false
                discoveryUiTimeoutTask?.let(uiHandler::removeCallbacks)
                discoveryUiTimeoutTask = null
                discoveryGeneration++
                updateDiscoverButton(discoverMenuBtn)
                continueDiscoveryBatch()
            }

            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {
                Log.w(tag, "mDNS discovery failed to stop: $errorCode")
                val listener = this
                uiHandler.post { handleDiscoveryStopFailed(listener) }
            }

            override fun onDiscoveryStopped(serviceType: String) {
                Log.i(tag, "mDNS discovery stopped: $serviceType")
                val listener = this
                uiHandler.post { finishDiscoveryStop(listener) }
            }

            override fun onServiceLost(serviceInfo: NsdServiceInfo) {
                uiHandler.post { handleLostService(serviceInfo) }
            }

            private fun handleLostService(serviceInfo: NsdServiceInfo) {
                if (generation != discoveryGeneration) return
                serviceResolutionCleanup.remove(serviceInfo.serviceName)?.invoke()
                val changed = synchronized(discoveredServers) {
                    val oldUrl = discoveredServiceUrls.remove(serviceInfo.serviceName)
                    oldUrl != null && !discoveredServiceUrls.containsValue(oldUrl) && discoveredServers.remove(oldUrl)
                }
                if (changed) updateDiscoverButton(discoverMenuBtn)
            }

            override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                uiHandler.post { handleFoundService(serviceInfo) }
            }

            private fun handleFoundService(serviceInfo: NsdServiceInfo) {
                val serviceType = serviceInfo.serviceType ?: return
                if (!activityResumed || generation != discoveryGeneration ||
                    !serviceType.equals("_clipcascade._tcp.", ignoreCase = true)
                ) {
                    return
                }
                if (discoveredServiceUrls.containsKey(serviceInfo.serviceName) ||
                    serviceResolutionCleanup.containsKey(serviceInfo.serviceName) ||
                    pendingServiceResolutions.any { it.serviceName == serviceInfo.serviceName }
                ) {
                    return
                }
                if (Build.VERSION.SDK_INT >= 34) {
                    resolveServiceUpdates(manager, serviceInfo, discoverMenuBtn, generation)
                    return
                }
                pendingServiceResolutions.addLast(serviceInfo)
                resolveNextService(discoverMenuBtn, generation)
            }
        }

        discoveryListener = listener
        try {
            manager.discoverServices("_clipcascade._tcp.", NsdManager.PROTOCOL_DNS_SD, listener)
        } catch (e: Exception) {
            discoveryListener = null
            discoveryUiScanning = false
            discoveryUiTimeoutTask?.let(uiHandler::removeCallbacks)
            discoveryUiTimeoutTask = null
            discoveryGeneration++
            updateDiscoverButton(discoverMenuBtn)
            Log.w(tag, "mDNS discover start failed", e)
            continueDiscoveryBatch()
        }
    }

    // Android 14+ 每个服务使用独立的回调，可同时解析多个服务，并接收 IP 更新。
    // 旧系统的 resolveService 仍按平台要求串行执行。
    @RequiresApi(34)
    private fun resolveServiceUpdates(
        manager: NsdManager,
        service: NsdServiceInfo,
        discoverMenuBtn: Button,
        generation: Int
    ) {
        val callback = object : NsdManager.ServiceInfoCallback {
            override fun onServiceInfoCallbackRegistrationFailed(errorCode: Int) {
                if (generation != discoveryGeneration) return
                serviceResolutionCleanup.remove(service.serviceName)
                Log.d(tag, "mDNS service callback failed: $errorCode")
            }

            override fun onServiceUpdated(info: NsdServiceInfo) {
                if (generation != discoveryGeneration || !activityResumed) return
                val manager = connectivityManager
                val network = activeNetwork ?: manager?.activeNetwork
                val localAddresses = network?.let { manager?.getLinkProperties(it)?.linkAddresses }.orEmpty()
                val candidates = info.hostAddresses
                    .filter { !it.isLoopbackAddress && !it.isAnyLocalAddress && !it.isLinkLocalAddress }
                    .filter { address -> address.hostAddress?.let { isUsableDiscoveryUrl(buildHttpUrl(it, info.port)) } == true }
                    .sortedWith(compareBy<InetAddress>({ address ->
                        // 服务可能同时广播 Wi-Fi、Hyper-V 和 VMware 地址，优先选择与手机同网段的地址。
                        if (localAddresses.any { local ->
                            val bytes = address.address
                            val localBytes = local.address.address
                            val shift = bytes.size * 8 - local.prefixLength
                            bytes.size == localBytes.size && shift >= 0 &&
                                BigInteger(1, bytes).shiftRight(shift) == BigInteger(1, localBytes).shiftRight(shift)
                        }) 0 else 1
                    }, { if (it is Inet4Address) 0 else 1 }, {
                        discoveryRank(buildHttpUrl(it.hostAddress.orEmpty(), info.port))
                    }))
                val host = candidates.firstOrNull()?.hostAddress ?: return
                addDiscoveredServer(buildHttpUrl(host, info.port), service.serviceName, discoverMenuBtn)
            }

            override fun onServiceLost() {
                if (generation != discoveryGeneration) return
                synchronized(discoveredServers) {
                    val oldUrl = discoveredServiceUrls.remove(service.serviceName)
                    if (oldUrl != null && !discoveredServiceUrls.containsValue(oldUrl)) discoveredServers.remove(oldUrl)
                }
                updateDiscoverButton(discoverMenuBtn)
            }

            override fun onServiceInfoCallbackUnregistered() {}
        }
        serviceResolutionCleanup[service.serviceName] = {
            try {
                manager.unregisterServiceInfoCallback(callback)
            } catch (e: Exception) {
                Log.d(tag, "mDNS callback cleanup failed", e)
            }
        }
        try {
            manager.registerServiceInfoCallback(service, mainExecutor, callback)
        } catch (e: Exception) {
            serviceResolutionCleanup.remove(service.serviceName)
            Log.d(tag, "mDNS service callback failed to run", e)
        }
    }

    private fun clearServiceResolutions() {
        serviceResolutionCleanup.values.toList().forEach { it() }
        serviceResolutionCleanup.clear()
    }

    @Suppress("DEPRECATION")
    private fun resolveNextService(discoverMenuBtn: Button, generation: Int) {
        if (resolveInFlight || generation != discoveryGeneration) return
        val serviceInfo = pendingServiceResolutions.pollFirst() ?: return
        val manager = nsdManager ?: return
        resolveInFlight = true
        try {
            manager.resolveService(serviceInfo, object : NsdManager.ResolveListener {
                override fun onResolveFailed(info: NsdServiceInfo, errorCode: Int) {
                    uiHandler.post {
                        if (generation != discoveryGeneration) return@post
                        resolveInFlight = false
                        Log.d(tag, "mDNS resolve failed: $errorCode")
                        resolveNextService(discoverMenuBtn, generation)
                    }
                }

                override fun onServiceResolved(info: NsdServiceInfo) {
                    uiHandler.post {
                        if (generation != discoveryGeneration) return@post
                        resolveInFlight = false
                        val host = info.host?.hostAddress ?: info.host?.hostName
                        if (!host.isNullOrBlank()) {
                            addDiscoveredServer(
                                url = buildHttpUrl(host, info.port),
                                serviceName = info.serviceName,
                                discoverMenuBtn = discoverMenuBtn
                            )
                        }
                        resolveNextService(discoverMenuBtn, generation)
                    }
                }
            })
        } catch (e: Exception) {
            resolveInFlight = false
            Log.d(tag, "mDNS resolve failed to run", e)
            resolveNextService(discoverMenuBtn, generation)
        }
    }

    private fun stopServerDiscovery(restartAfterStop: Boolean = false) {
        // 先使旧解析结果失效，停止系统搜索与 UI 超时必须是同一个生命周期。
        discoveryGeneration++
        discoveryUiScanning = false
        discoveryUiTimeoutTask?.let(uiHandler::removeCallbacks)
        discoveryUiTimeoutTask = null
        clearServiceResolutions()
        resolveInFlight = false
        pendingServiceResolutions.clear()
        discoveryRestartPending = discoveryRestartPending || restartAfterStop
        val manager = nsdManager
        val listener = discoveryListener
        if (manager == null || listener == null) {
            if (discoveryRestartPending && activityResumed) {
                discoveryRestartPending = false
                startNextDiscoveryRound(discoverButton)
            }
            return
        }
        if (discoveryStopRequested) return
        discoveryStopRequested = true
        try {
            manager.stopServiceDiscovery(listener)
        } catch (e: Exception) {
            Log.d(tag, "mDNS stop failed", e)
            handleDiscoveryStopFailed(listener)
        }
    }

    private fun handleDiscoveryStopFailed(listener: NsdManager.DiscoveryListener) {
        if (discoveryListener !== listener) return
        discoveryStopRequested = false
        discoveryStopFailed = true
        cancelDiscoveryCallbacks()
        discoveryStatusText.text = "搜索停止失败，请稍后重试"
        updateDiscoverButton(discoverButton)
        // 保留 listener，后续清理仍可尝试停止；禁止同时开启另一轮搜索。
    }

    private fun finishDiscoveryStop(listener: NsdManager.DiscoveryListener) {
        if (discoveryListener !== listener) return
        val previouslyFailed = discoveryStopFailed
        discoveryListener = null
        discoveryStopRequested = false
        discoveryStopFailed = false
        discoveryRunning = false
        resolveInFlight = false
        pendingServiceResolutions.clear()
        updateDiscoverButton(discoverButton)
        if (previouslyFailed || !activityResumed || !discoveryBatchActive) return
        if (discoveryRestartPending) {
            discoveryRestartPending = false
            startNextDiscoveryRound(discoverButton)
        } else {
            continueDiscoveryBatch()
        }
    }

    private fun addDiscoveredServer(
        url: String,
        serviceName: String,
        discoverMenuBtn: Button
    ) {
        val normalized = url.trim()
        if (normalized.isBlank() || !isUsableDiscoveryUrl(normalized)) return
        synchronized(discoveredServers) {
            val oldUrl = discoveredServiceUrls.put(serviceName, normalized)
            if (oldUrl != null && oldUrl != normalized && !discoveredServiceUrls.containsValue(oldUrl)) {
                discoveredServers.remove(oldUrl)
            }
            discoveredServers.add(normalized)
        }
        updateDiscoverButton(discoverMenuBtn)
        discoveryStatusText.text = "发现服务，搜索结束后点击“发现”选择"
    }

    private fun scheduleDiscoveryTimeout(discoverMenuBtn: Button, generation: Int) {
        discoveryUiTimeoutTask?.let(uiHandler::removeCallbacks)
        val task = Runnable {
            if (generation != discoveryGeneration || !activityResumed) return@Runnable
            discoveryUiTimeoutTask = null
            discoveryUiScanning = false
            updateDiscoverButton(discoverMenuBtn)
            Log.i(tag, "mDNS round $discoveryRound/3 timed out; stopping discovery and resolutions")
            stopServerDiscovery()
        }
        discoveryUiTimeoutTask = task
        uiHandler.postDelayed(task, 5000L)
    }

    private fun cancelDiscoveryCallbacks() {
        val hadPendingSearch = discoveryBatchActive || discoveryUiScanning || discoveryRestartTask != null || discoveryStopRequested
        discoveryBatchActive = false
        discoveryGeneration++
        discoveryRestartTask?.let(uiHandler::removeCallbacks)
        discoveryUiTimeoutTask?.let(uiHandler::removeCallbacks)
        discoveryRestartTask = null
        discoveryUiTimeoutTask = null
        discoveryUiScanning = false
        discoveryRestartPending = false
        if (!activityResumed && hadPendingSearch && ::discoveryStatusText.isInitialized) {
            discoveryStatusText.text = "搜索已暂停，点击“发现”继续"
        }
        if (::discoverButton.isInitialized) updateDiscoverButton(discoverButton)
    }

    private fun updateDiscoverButton(btn: Button) {
        val count = synchronized(discoveredServers) { discoveredServers.size }
        btn.text = when {
            discoveryUiScanning && count > 0 -> "扫描中($count)"
            discoveryUiScanning -> "扫描中"
            count > 0 -> "发现($count)"
            else -> "发现"
        }
        btn.isEnabled = true
    }

    private fun showDiscoveredServersMenu(anchor: Button, serverInput: EditText) {
        val options = synchronized(discoveredServers) { discoveredServers.toList().sortedWith(discoveryUrlComparator) }
        if (options.isEmpty()) return
        val menu = PopupMenu(this, anchor)
        options.forEachIndexed { index, url -> menu.menu.add(0, index, index, url) }
        menu.setOnMenuItemClickListener { item ->
            val selected = options.getOrNull(item.itemId) ?: return@setOnMenuItemClickListener false
            serverInput.setText(selected)
            true
        }
        menu.show()
    }

    private fun buildHttpUrl(host: String, port: Int): String {
        val cleanHost = host.trim().trimEnd('.')
        return if (cleanHost.contains(":") && !cleanHost.startsWith("[")) {
            "http://[$cleanHost]:$port"
        } else {
            "http://$cleanHost:$port"
        }
    }

    private fun isUsableDiscoveryUrl(url: String): Boolean {
        val host = try {
            Uri.parse(url).host ?: return true
        } catch (_: Exception) {
            return true
        }
        if (host == "localhost" || host == "127.0.0.1") {
            return false
        }
        val parts = host.split(".").mapNotNull { it.toIntOrNull() }
        if (parts.size != 4) {
            return true
        }
        if (parts[0] == 198 && parts[1] in 18..19) {
            return false
        }
        if (parts[0] == 100 && parts[1] in 64..127) {
            return false
        }
        return true
    }

    private fun refreshHistoryList() {
        historyItems = ClipboardHistoryStore.list(this, limit = 20)
        updateClipboardList()
    }

    private fun updateClipboardList() {
        if (::clipboardList.isInitialized) {
            clipboardList.removeAllViews()
            if (historyItems.isEmpty()) {
                clipboardList.addView(emptyText("暂无剪贴板记录"))
            } else {
                clipboardList.addView(TextView(this).apply {
                    text = "共 ${historyItems.size} 条"
                    textSize = 12f
                    setTextColor(color(R.color.cc_text_secondary))
                    setPadding(dp(4), dp(2), dp(4), dp(8))
                })
                historyItems.forEachIndexed { index, item ->
                    clipboardList.addView(clipboardHistoryRow(item), blockParams(top = if (index == 0) 0 else 6))
                }
            }
        }
        if (::lastEventText.isInitialized) {
            val latest = historyItems.firstOrNull()
            lastEventText.text = if (latest == null) {
                "最近事件：暂无同步记录"
            } else {
                val direction = if (latest.direction == "received") "接收" else "发送"
                val type = when (latest.type) {
                    "image" -> "图片"
                    "file" -> "文件"
                    else -> "文本"
                }
                "最近事件：$direction$type ${formatTime(latest.timestamp)}"
            }
        }
    }

    private fun updateFileList() {
        if (!::deferredFileListView.isInitialized) {
            return
        }
        deferredFileListView.removeAllViews()
        if (deferredFileItems.isEmpty()) {
            deferredFileListView.addView(emptyText("暂无大文件记录"))
        } else {
            deferredFileListView.addView(TextView(this).apply {
                text = "共 ${deferredFileItems.size} 条"
                textSize = 12f
                setTextColor(color(R.color.cc_text_secondary))
                setPadding(dp(4), dp(2), dp(4), dp(8))
            })
            deferredFileItems.forEachIndexed { index, item ->
                deferredFileListView.addView(fileHistoryRow(item), blockParams(top = if (index == 0) 0 else 6))
            }
        }
    }

    private fun refreshDeferredFiles() {
        if (deferredRefreshInFlight) {
            return
        }
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        val serverURL = normalizeServerUrl(prefs.getString("ServerURL", "") ?: "")
        val username = prefs.getString("Username", "")?.trim().orEmpty()
        val password = prefs.getString("Password", "").orEmpty()
        if (serverURL.isBlank() || username.isBlank() || password.isBlank()) {
            return
        }

        deferredRefreshInFlight = true
        Thread {
            try {
                val items = apiSessionManager.withSession(serverURL, username, password) { cookie ->
                    fetchDeferredFiles(serverURL, cookie)
                }
                runOnUiThread {
                    deferredFileItems = items
                    updateFileList()
                }
            } catch (e: Exception) {
                Log.d(tag, "刷新服务端文件列表失败", e)
            } finally {
                deferredRefreshInFlight = false
            }
        }.start()
    }

    private fun handleDeferredFileClick(item: DeferredFileItem) {
        if (deferredDownloads.snapshot()[item.deferredID]?.finished == false) {
            Toast.makeText(this, "文件正在下载", Toast.LENGTH_SHORT).show()
            return
        }
        downloadedUriFor(item)?.let { uri ->
            openDownloadedFile(uri, item.mimeType, item.fileName)
            return
        }
        val downloadKey = item.relayID.ifBlank { item.deferredID }
        legacyDownloadedFileForKey(downloadKey)?.let { oldFile ->
            withDownloadsPermission {
                migrateLegacyDownload(item, downloadKey, oldFile)
            }
            return
        }
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        val serverURL = normalizeServerUrl(prefs.getString("ServerURL", "") ?: "")
        val username = prefs.getString("Username", "")?.trim().orEmpty()
        val password = prefs.getString("Password", "").orEmpty()
        if (serverURL.isBlank() || username.isBlank() || password.isBlank()) {
            Toast.makeText(this, "请先保存服务器账号", Toast.LENGTH_SHORT).show()
            return
        }
        if (item.status == "ready" && item.downloadURL.isNotBlank()) {
            withDownloadsPermission {
                downloadReadyDeferredFile(item, serverURL, username, password)
            }
            return
        }
        if (item.status == "requested" || item.status == "uploading") {
            Toast.makeText(this, "正在等待源设备上传", Toast.LENGTH_SHORT).show()
            return
        }
        Toast.makeText(this, "正在请求文件：${item.fileName}", Toast.LENGTH_SHORT).show()
        Thread {
            try {
                apiSessionManager.withSession(serverURL, username, password) { cookie ->
                    requestDeferredFile(serverURL, cookie, item.deferredID)
                }
                runOnUiThread {
                    Toast.makeText(this, "已请求源设备上传，稍后刷新查看进度", Toast.LENGTH_LONG).show()
                    refreshDeferredFiles()
                }
            } catch (e: Exception) {
                Log.e(tag, "处理服务端文件失败", e)
                runOnUiThread {
                    Toast.makeText(this, "文件处理失败：${e.message}", Toast.LENGTH_LONG).show()
                }
            }
        }.start()
    }

    private fun migrateLegacyDownload(item: DeferredFileItem, key: String, oldFile: File) {
        Toast.makeText(this, "正在迁移到 Download：${item.fileName}", Toast.LENGTH_SHORT).show()
        Thread {
            try {
                val download = PublicDownloadStore.saveFile(this, oldFile, item.fileName, item.mimeType)
                markRelayDownloaded(key, download.uri)
                oldFile.delete()
                runOnUiThread {
                    updateFileList()
                    Toast.makeText(this, "已迁移到 Download/${download.fileName}", Toast.LENGTH_LONG).show()
                    openDownloadedFile(download.uri, item.mimeType, download.fileName)
                }
            } catch (e: Exception) {
                Log.e(tag, "迁移旧下载文件失败", e)
                runOnUiThread {
                    Toast.makeText(this, "文件迁移失败：${e.message}", Toast.LENGTH_LONG).show()
                }
            }
        }.start()
    }

    private fun downloadReadyDeferredFile(
        item: DeferredFileItem,
        serverURL: String,
        username: String,
        password: String
    ) {
        if (!deferredDownloads.start(item.deferredID, item.fileSize)) {
            Toast.makeText(this, "文件正在下载", Toast.LENGTH_SHORT).show()
            return
        }
        Toast.makeText(this, "正在下载：${item.fileName}", Toast.LENGTH_SHORT).show()
        val appContext = applicationContext
        val sessionManager = ApiSessionManager(
            context = appContext,
            normalizeServerUrl = ::normalizeServerUrl,
            login = ::loginForApi
        )
        Thread {
            try {
                val download = sessionManager.withSession(serverURL, username, password) { cookie ->
                    downloadDeferredFile(serverURL, cookie, item, appContext) { bytes, total ->
                        deferredDownloads.progress(item.deferredID, bytes, total)
                    }
                }
                val key = item.relayID.ifBlank { item.deferredID }
                if (key.isNotBlank()) {
                    appContext.getSharedPreferences("clipcascade", Context.MODE_PRIVATE).edit()
                        .putString("DownloadedFileUri_$key", download.uri.toString())
                        .remove("DownloadedFile_$key")
                        .apply()
                }
                deferredDownloads.finish(item.deferredID, result = DeferredDownloadTracker.Result(
                    download.uri.toString(), download.fileName, item.mimeType
                ))
            } catch (e: Exception) {
                Log.e("ClipCascade_UI", "下载服务端大文件失败", e)
                deferredDownloads.finish(item.deferredID, error = e.message ?: "未知错误")
            }
        }.start()
    }

    private fun showDeferredDownloadUpdates() {
        val finished = deferredDownloads.consumeFinished()
        updateFileList()
        finished.forEach { state ->
            val result = state.result
            if (result != null) {
                Toast.makeText(this, "已保存到 Download/${result.fileName}", Toast.LENGTH_LONG).show()
                openDownloadedFile(Uri.parse(result.uri), result.mimeType, result.fileName)
            } else {
                Toast.makeText(this, "文件下载失败：${state.error}", Toast.LENGTH_LONG).show()
            }
        }
    }

    private fun openHistoryImage(item: ClipboardHistoryItem) {
        val path = item.imagePath
        if (path.isNullOrBlank()) {
            Toast.makeText(this, "图片文件不存在", Toast.LENGTH_SHORT).show()
            return
        }
        val file = File(path)
        if (!file.exists()) {
            Toast.makeText(this, "图片文件已被系统清理", Toast.LENGTH_SHORT).show()
            return
        }
        showImagePreview(file)
    }

    private fun saveHistoryImageToDownloads(item: ClipboardHistoryItem) {
        val file = item.imagePath?.let(::File)
        if (file == null || !file.isFile) {
            Toast.makeText(this, "图片文件已被系统清理", Toast.LENGTH_SHORT).show()
            return
        }
        withDownloadsPermission {
            Thread {
                try {
                    val extension = file.extension.ifBlank { "img" }
                    val mimeType = when (extension.lowercase()) {
                        "png" -> "image/png"
                        "jpg", "jpeg" -> "image/jpeg"
                        "webp" -> "image/webp"
                        "gif" -> "image/gif"
                        else -> "application/octet-stream"
                    }
                    val download = PublicDownloadStore.saveFile(
                        context = this,
                        source = file,
                        fileName = "ClipCascade-${item.timestamp}.$extension",
                        mimeType = mimeType
                    )
                    runOnUiThread {
                        Toast.makeText(this, "图片已保存到 Download/${download.fileName}", Toast.LENGTH_LONG).show()
                    }
                } catch (e: Exception) {
                    Log.e(tag, "保存图片到 Download 失败", e)
                    runOnUiThread {
                        Toast.makeText(this, "图片保存失败：${e.message}", Toast.LENGTH_LONG).show()
                    }
                }
            }.start()
        }
    }

    private fun downloadHistoryFile(item: ClipboardHistoryItem) {
        val fileName = item.fileName?.ifBlank { item.text } ?: item.text
        val mimeType = item.mimeType?.ifBlank { "application/octet-stream" } ?: "application/octet-stream"
        val localFile = item.localFilePath?.takeIf { it.isNotBlank() }?.let(::File)
        if (localFile != null) {
            if (!localFile.isFile) {
                Toast.makeText(this, "这个临时小文件已被系统清理", Toast.LENGTH_LONG).show()
                return
            }
            withDownloadsPermission {
                saveLocalHistoryFile(localFile, fileName, mimeType)
            }
            return
        }

        val relayID = item.relayID?.trim().orEmpty()
        if (relayID.isBlank()) {
            Toast.makeText(this, "这条旧记录没有下载信息", Toast.LENGTH_LONG).show()
            return
        }
        downloadedUriForKey(relayID)?.let { uri ->
            openDownloadedFile(uri, mimeType, fileName)
            return
        }
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        val serverURL = normalizeServerUrl(prefs.getString("ServerURL", "") ?: "")
        val username = prefs.getString("Username", "")?.trim().orEmpty()
        val password = prefs.getString("Password", "").orEmpty()
        if (serverURL.isBlank() || username.isBlank() || password.isBlank()) {
            Toast.makeText(this, "请先保存服务器账号", Toast.LENGTH_SHORT).show()
            return
        }
        withDownloadsPermission {
            Toast.makeText(this, "正在下载：$fileName", Toast.LENGTH_SHORT).show()
            Thread {
                try {
                    val download = apiSessionManager.withSession(serverURL, username, password) { cookie ->
                        downloadRelayFile(serverURL, cookie, relayID, fileName, mimeType, this)
                    }
                    markRelayDownloaded(relayID, download.uri)
                    runOnUiThread {
                        Toast.makeText(this, "已保存到 Download/${download.fileName}", Toast.LENGTH_LONG).show()
                        openDownloadedFile(download.uri, mimeType, download.fileName)
                    }
                } catch (e: Exception) {
                    Log.e(tag, "下载剪贴板文件失败", e)
                    runOnUiThread {
                        Toast.makeText(this, "文件下载失败：${e.message}", Toast.LENGTH_LONG).show()
                    }
                }
            }.start()
        }
    }

    private fun saveLocalHistoryFile(source: File, fileName: String, mimeType: String) {
        Toast.makeText(this, "正在保存：$fileName", Toast.LENGTH_SHORT).show()
        Thread {
            try {
                val download = PublicDownloadStore.saveFile(this, source, fileName, mimeType)
                runOnUiThread {
                    Toast.makeText(this, "已保存到 Download/${download.fileName}", Toast.LENGTH_LONG).show()
                    openDownloadedFile(download.uri, mimeType, download.fileName)
                }
            } catch (e: Exception) {
                Log.e(tag, "保存剪贴板小文件失败", e)
                runOnUiThread {
                    Toast.makeText(this, "文件保存失败：${e.message}", Toast.LENGTH_LONG).show()
                }
            }
        }.start()
    }

    private fun showImagePreview(file: File) {
        val bitmap = decodePreviewBitmap(file)
        if (bitmap == null) {
            Toast.makeText(this, "图片无法预览", Toast.LENGTH_SHORT).show()
            return
        }

        val imageView = ImageView(this).apply {
            setImageBitmap(bitmap)
            adjustViewBounds = true
            scaleType = ImageView.ScaleType.FIT_CENTER
            setBackgroundColor(Color.BLACK)
            setPadding(dp(12), dp(12), dp(12), dp(12))
        }
        Dialog(this).apply {
            requestWindowFeature(Window.FEATURE_NO_TITLE)
            setContentView(imageView)
            window?.setBackgroundDrawable(ColorDrawable(Color.BLACK))
            window?.setLayout(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
            imageView.setOnClickListener { dismiss() }
            show()
            window?.setLayout(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        }
    }

    private fun decodePreviewBitmap(file: File): Bitmap? {
        val metrics = resources.displayMetrics
        val maxWidth = maxOf(metrics.widthPixels, 1)
        val maxHeight = maxOf(metrics.heightPixels, 1)
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(file.absolutePath, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) {
            return null
        }

        var sampleSize = 1
        while (bounds.outWidth / sampleSize > maxWidth * 2 || bounds.outHeight / sampleSize > maxHeight * 2) {
            sampleSize *= 2
        }
        return BitmapFactory.decodeFile(
            file.absolutePath,
            BitmapFactory.Options().apply { inSampleSize = sampleSize }
        )
    }

    private fun openDownloadedFile(uri: Uri, mimeType: String, fileName: String) {
        val resolvedMime = resolveOpenMimeType(fileName, mimeType)
        if (resolvedMime == APK_MIME_TYPE) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !packageManager.canRequestPackageInstalls()) {
                Toast.makeText(this, "请先允许 ClipCascade 安装应用，授权后返回再点一次即可安装", Toast.LENGTH_LONG).show()
                try {
                    startActivity(
                        Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES).apply {
                            data = Uri.parse("package:$packageName")
                        }
                    )
                } catch (_: Exception) {
                }
                return
            }
            val installIntent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, APK_MIME_TYPE)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            try {
                // APK 直接交由系统安装器打开，不走 chooser 推荐浏览器
                startActivity(installIntent)
                return
            } catch (e: Exception) {
                Log.w(tag, "直接唤起系统安装器失败，降级使用系统选择框", e)
            }
        }
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, resolvedMime)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        try {
            startActivity(Intent.createChooser(intent, "打开文件"))
        } catch (_: Exception) {
            Toast.makeText(this, "文件已保存，但没有可打开的应用：$fileName", Toast.LENGTH_LONG).show()
        }
    }

    private fun deferredStatusLabel(item: DeferredFileItem): String {
        val key = item.relayID.ifBlank { item.deferredID }
        if (downloadedUriFor(item) != null || legacyDownloadedFileForKey(key) != null) {
            return "已下载"
        }
        return when (item.status) {
            "pending" -> "待请求"
            "requested" -> "已请求"
            "uploading" -> "上传中"
            "ready" -> "可下载"
            "failed" -> "失败"
            else -> item.status.ifBlank { "文件" }
        }
    }

    private fun downloadedUriFor(item: DeferredFileItem): Uri? {
        val key = item.relayID.ifBlank { item.deferredID }
        return downloadedUriForKey(key)
    }

    private fun downloadedUriForKey(key: String): Uri? {
        if (key.isBlank()) return null
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        val uriValue = prefs.getString("DownloadedFileUri_$key", "")?.trim().orEmpty()
        if (uriValue.isNotBlank()) {
            val uri = Uri.parse(uriValue)
            if (PublicDownloadStore.isAvailable(this, uri)) {
                return uri
            }
        }
        return null
    }

    private fun legacyDownloadedFileForKey(key: String): File? {
        if (key.isBlank()) return null
        val prefs = getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
        val path = prefs.getString("DownloadedFile_$key", "")?.trim().orEmpty()
        val oldFile = path.takeIf { it.isNotBlank() }?.let(::File)
        return oldFile?.takeIf { it.isFile }
    }

    private fun markRelayDownloaded(key: String, uri: Uri) {
        if (key.isBlank()) return
        getSharedPreferences("clipcascade", Context.MODE_PRIVATE)
            .edit()
            .putString("DownloadedFileUri_$key", uri.toString())
            .remove("DownloadedFile_$key")
            .apply()
    }

    private fun withDownloadsPermission(action: () -> Unit) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q || ContextCompat.checkSelfPermission(
                this,
                Manifest.permission.WRITE_EXTERNAL_STORAGE
            ) == PackageManager.PERMISSION_GRANTED
        ) {
            action()
            return
        }
        pendingDownloadAction = action
        ActivityCompat.requestPermissions(
            this,
            arrayOf(Manifest.permission.WRITE_EXTERNAL_STORAGE),
            reqWriteDownloads
        )
    }

    private fun clipboardHistoryRow(item: ClipboardHistoryItem): View {
        val row = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(10), dp(8), dp(10), dp(8))
            background = android.graphics.drawable.GradientDrawable().apply {
                cornerRadius = dp(8).toFloat()
                setColor(color(R.color.cc_surface_variant))
            }
            setOnClickListener {
                when (item.type) {
                    "image" -> openHistoryImage(item)
                    "file" -> downloadHistoryFile(item)
                    else -> {
                        val content = item.fullText.ifBlank { item.text }
                        ClipCascadeBackgroundService.markLocalHistoryCopy(content)
                        val clipboard = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                        clipboard.setPrimaryClip(ClipData.newPlainText("ClipCascade", content))
                        Toast.makeText(this@MainActivity, "已回填到系统剪贴板", Toast.LENGTH_SHORT).show()
                    }
                }
            }
        }
        if (item.type == "image") {
            row.addView(ImageView(this).apply {
                scaleType = ImageView.ScaleType.CENTER_CROP
                val bitmap = item.imagePath?.let { BitmapFactory.decodeFile(it, BitmapFactory.Options().apply { inSampleSize = 4 }) }
                if (bitmap != null) {
                    setImageBitmap(bitmap)
                } else {
                    setImageResource(android.R.drawable.ic_menu_gallery)
                }
            }, LinearLayout.LayoutParams(dp(52), dp(52)))
        }
        row.addView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            val direction = if (item.direction == "received") "接收" else "发送"
            val type = when (item.type) {
                "image" -> "图片"
                "file" -> "文件"
                else -> "文本"
            }
            val sizeLabel = if (item.type == "file" && item.fileSize > 0L) {
                " · ${android.text.format.Formatter.formatShortFileSize(this@MainActivity, item.fileSize)}"
            } else {
                ""
            }
            addView(TextView(this@MainActivity).apply {
                text = "$direction$type$sizeLabel · ${formatTime(item.timestamp)}"
                textSize = 12f
                setTextColor(color(R.color.cc_text_secondary))
            })
            addView(TextView(this@MainActivity).apply {
                text = when (item.type) {
                    "image" -> "点击打开图片"
                    "file" -> item.fileName ?: item.text
                    else -> item.text
                }
                textSize = 15f
                maxLines = 2
                setTextColor(color(R.color.cc_text_primary))
            })
        }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f).apply {
            if (item.type == "image") marginStart = dp(12)
        })
        if (item.type == "image" || item.type == "file") {
            row.addView(downloadIconButton {
                if (item.type == "image") {
                    saveHistoryImageToDownloads(item)
                } else {
                    downloadHistoryFile(item)
                }
            }, LinearLayout.LayoutParams(dp(44), dp(44)))
        }
        return row
    }

    private fun downloadIconButton(action: () -> Unit): ImageButton {
        return ImageButton(this).apply {
            setImageResource(android.R.drawable.stat_sys_download_done)
            setColorFilter(color(R.color.cc_primary))
            background = null
            contentDescription = "保存到 Download"
            tooltipText = "保存到 Download"
            setPadding(dp(10), dp(10), dp(10), dp(10))
            setOnClickListener { action() }
        }
    }

    private fun fileHistoryRow(item: DeferredFileItem): View {
        val download = deferredDownloads.snapshot()[item.deferredID]?.takeIf { !it.finished }
        val percent = when {
            download != null -> download.percent
            item.status == "uploading" -> item.uploadPercent.coerceIn(0, 100)
            else -> null
        }
        val status = when {
            download != null && percent == 100 -> "正在保存"
            download != null -> "下载中"
            else -> deferredStatusLabel(item)
        }
        val progressLabel = percent?.let { " $it%" }.orEmpty()
        return LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(10), dp(8), dp(10), dp(8))
            background = android.graphics.drawable.GradientDrawable().apply {
                cornerRadius = dp(8).toFloat()
                setColor(color(R.color.cc_surface_variant))
            }
            setOnClickListener { handleDeferredFileClick(item) }
            addView(TextView(this@MainActivity).apply {
                text = "$status$progressLabel · ${item.fileSizeHuman}"
                textSize = 12f
                setTextColor(color(R.color.cc_text_secondary))
            })
            addView(TextView(this@MainActivity).apply {
                text = item.fileName
                textSize = 15f
                maxLines = 2
                setTextColor(color(R.color.cc_text_primary))
            })
            if (download != null || item.status == "uploading" || item.status == "requested") {
                addView(ProgressBar(this@MainActivity, null, android.R.attr.progressBarStyleHorizontal).apply {
                    max = 100
                    isIndeterminate = percent == null
                    if (percent != null) progress = percent
                    progressTintList = ColorStateList.valueOf(color(R.color.cc_primary))
                    indeterminateTintList = ColorStateList.valueOf(color(R.color.cc_primary))
                    contentDescription = "$status$progressLabel"
                }, blockParams(top = 6))
            }
        }
    }

    private fun emptyText(textValue: String): TextView {
        return TextView(this).apply {
            text = textValue
            textSize = 15f
            setTextColor(color(R.color.cc_text_secondary))
            setPadding(dp(12), dp(18), dp(12), dp(18))
        }
    }

    private fun setHistoryTab(tab: HistoryTab) {
        activeHistoryTab = tab
        clipboardList.visibility = if (tab == HistoryTab.CLIPBOARD) View.VISIBLE else View.GONE
        deferredFileListView.visibility = if (tab == HistoryTab.FILES) View.VISIBLE else View.GONE
        clipboardTabButton.alpha = if (tab == HistoryTab.CLIPBOARD) 1f else 0.72f
        filesTabButton.alpha = if (tab == HistoryTab.FILES) 1f else 0.72f
        styleTabButton(clipboardTabButton, tab == HistoryTab.CLIPBOARD)
        styleTabButton(filesTabButton, tab == HistoryTab.FILES)
        if (tab == HistoryTab.CLIPBOARD) {
            refreshHistoryList()
        } else {
            refreshDeferredFiles()
            if (activityResumed) startDeferredRefreshLoop()
        }
    }

    private fun styleTabButton(button: MaterialButton, selected: Boolean) {
        button.stateListAnimator = null
        button.elevation = 0f
        button.translationZ = 0f
        button.setTextColor(color(if (selected) R.color.cc_primary else R.color.cc_text_secondary))
        button.backgroundTintList = ColorStateList.valueOf(
            color(if (selected) R.color.cc_surface else R.color.cc_surface_variant)
        )
        button.strokeWidth = 0
    }

    private fun startDeferredRefreshLoop() {
        stopDeferredRefreshLoop()
        deferredRefreshTask = object : Runnable {
            override fun run() {
                if (activeHistoryTab == HistoryTab.FILES) {
                    refreshDeferredFiles()
                }
                uiHandler.postDelayed(this, if (activeHistoryTab == HistoryTab.FILES) 2000L else 8000L)
            }
        }
        uiHandler.post(deferredRefreshTask!!)
    }

    private fun stopDeferredRefreshLoop() {
        deferredRefreshTask?.let { uiHandler.removeCallbacks(it) }
        deferredRefreshTask = null
    }

    private fun card(title: String, subtitle: String, showHeader: Boolean = true): LinearLayout {
        val card = MaterialCardView(this).apply {
            radius = dp(14).toFloat()
            cardElevation = 0f
            setCardBackgroundColor(color(R.color.cc_surface))
            strokeColor = color(R.color.cc_outline)
            strokeWidth = dp(1)
        }
        val inner = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(16), dp(15), dp(16), dp(16))
        }
        if (showHeader) {
            inner.addView(TextView(this).apply {
                text = title
                textSize = 16.5f
                typeface = android.graphics.Typeface.DEFAULT_BOLD
                setTextColor(color(R.color.cc_text_primary))
            })
            inner.addView(TextView(this).apply {
                text = subtitle
                textSize = 12.5f
                setTextColor(color(R.color.cc_text_secondary))
                setPadding(0, dp(3), 0, dp(12))
            })
        }
        card.addView(inner)
        return object : LinearLayout(this) {
            init {
                orientation = VERTICAL
                super.addView(card, ViewGroup.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.WRAP_CONTENT
                ))
            }

            override fun addView(child: View?) {
                inner.addView(child)
            }

            override fun addView(child: View?, params: ViewGroup.LayoutParams?) {
                inner.addView(child, params)
            }
        }
    }

    private fun styleInputField(edit: EditText) {
        edit.textSize = 14f
        edit.setTextColor(color(R.color.cc_text_primary))
        edit.setHintTextColor(color(R.color.cc_text_secondary))
        edit.setPadding(dp(12), dp(8), dp(12), dp(8))
        edit.background = android.graphics.drawable.GradientDrawable().apply {
            cornerRadius = dp(10).toFloat()
            setColor(color(R.color.cc_background))
            setStroke(dp(1), color(R.color.cc_outline))
        }
    }

    private fun stylePrimaryButton(button: MaterialButton) {
        button.cornerRadius = dp(10)
        button.insetTop = 0
        button.insetBottom = 0
        button.stateListAnimator = null
        button.elevation = 0f
        button.translationZ = 0f
        button.backgroundTintList = ColorStateList.valueOf(color(R.color.cc_primary))
        button.setTextColor(color(R.color.cc_on_primary))
        button.textSize = 13.5f
    }

    private fun styleTonalButton(button: MaterialButton) {
        button.cornerRadius = dp(10)
        button.insetTop = 0
        button.insetBottom = 0
        button.stateListAnimator = null
        button.elevation = 0f
        button.translationZ = 0f
        button.backgroundTintList = ColorStateList.valueOf(color(R.color.cc_surface))
        button.setTextColor(color(R.color.cc_text_primary))
        button.strokeColor = ColorStateList.valueOf(color(R.color.cc_outline))
        button.strokeWidth = dp(1)
        button.textSize = 13f
    }

    private fun permissionButton(title: String, subtitle: String, action: () -> Unit): PermissionRow {
        lateinit var statusText: TextView
        lateinit var actionButton: MaterialButton
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(12), dp(10), dp(12), dp(10))
            background = android.graphics.drawable.GradientDrawable().apply {
                cornerRadius = dp(10).toFloat()
                setColor(color(R.color.cc_surface_variant))
            }
            addView(LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.VERTICAL
                addView(TextView(this@MainActivity).apply {
                    text = title
                    textSize = 15f
                    typeface = android.graphics.Typeface.DEFAULT_BOLD
                    setTextColor(color(R.color.cc_text_primary))
                })
                addView(TextView(this@MainActivity).apply {
                    text = subtitle
                    textSize = 12f
                    setTextColor(color(R.color.cc_text_secondary))
                })
                statusText = TextView(this@MainActivity).apply {
                    text = "检查中"
                    textSize = 12f
                    setTextColor(color(R.color.cc_warning))
                    setPadding(0, dp(4), 0, 0)
                }
                addView(statusText)
            }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            actionButton = MaterialButton(this@MainActivity).apply {
                text = "设置"
                minWidth = dp(84)
                styleTonalButton(this)
                setOnClickListener { action() }
            }
            addView(actionButton, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, dp(36)).apply {
                marginStart = dp(8)
            })
        }
        return PermissionRow(root, statusText, actionButton)
    }

    private fun batteryPermissionButton(): PermissionRow {
        lateinit var statusText: TextView
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(12), dp(10), dp(12), dp(10))
            background = android.graphics.drawable.GradientDrawable().apply {
                cornerRadius = dp(10).toFloat()
                setColor(color(R.color.cc_surface_variant))
            }
            addView(LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.VERTICAL
                addView(TextView(this@MainActivity).apply {
                    text = "后台保活设置"
                    textSize = 15f
                    typeface = android.graphics.Typeface.DEFAULT_BOLD
                    setTextColor(color(R.color.cc_text_primary))
                })
                addView(TextView(this@MainActivity).apply {
                    text = "单应用省电策略和 Android 底层电池优化分开设置"
                    textSize = 12f
                    setTextColor(color(R.color.cc_text_secondary))
                })
                statusText = TextView(this@MainActivity).apply {
                    text = "检查中"
                    textSize = 12f
                    setTextColor(color(R.color.cc_warning))
                    setPadding(0, dp(4), 0, 0)
                }
                addView(statusText)
            }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            addView(LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.VERTICAL
                addView(MaterialButton(this@MainActivity).apply {
                    text = "省电策略"
                    minWidth = dp(84)
                    styleTonalButton(this)
                    setOnClickListener { requestVendorBatterySettings() }
                }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, dp(36)))
                addView(MaterialButton(this@MainActivity).apply {
                    text = "系统底层"
                    minWidth = dp(84)
                    styleTonalButton(this)
                    setOnClickListener { requestSystemBatterySettings() }
                }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, dp(36)).apply {
                    topMargin = dp(6)
                })
            }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
                marginStart = dp(8)
            })
        }
        return PermissionRow(root, statusText, MaterialButton(this))
    }

    private fun blockParams(top: Int = 0): LinearLayout.LayoutParams {
        return LinearLayout.LayoutParams(
            ViewGroup.LayoutParams.MATCH_PARENT,
            ViewGroup.LayoutParams.WRAP_CONTENT
        ).apply {
            topMargin = dp(top)
        }
    }

    private fun dp(value: Int): Int {
        return (value * resources.displayMetrics.density).toInt()
    }

    private fun color(resId: Int): Int {
        return ContextCompat.getColor(this, resId)
    }

    companion object {
        private val discoveryUrlComparator = Comparator<String> { left, right ->
            discoveryRank(left).compareTo(discoveryRank(right))
        }

        private fun discoveryRank(url: String): Int {
            val host = Uri.parse(url).host ?: return 50
            val parts = host.split(".").mapNotNull { it.toIntOrNull() }
            if (parts.size != 4) {
                return 50
            }
            if (parts[0] == 192 && parts[1] == 168) {
                return 0
            }
            if (parts[0] == 10) {
                return 1
            }
            if (parts[0] == 172 && parts[1] in 16..31) {
                return 2
            }
            return 10
        }
    }

    private data class PermissionRow(
        val root: LinearLayout,
        val statusText: TextView,
        val actionButton: MaterialButton
    )

    private enum class HistoryTab {
        CLIPBOARD,
        FILES
    }

}
