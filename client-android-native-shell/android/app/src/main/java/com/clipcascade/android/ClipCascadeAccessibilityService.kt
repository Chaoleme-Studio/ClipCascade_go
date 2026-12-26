package com.clipcascade.android

import android.accessibilityservice.AccessibilityService
import android.content.Intent
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import java.util.Locale

class ClipCascadeAccessibilityService : AccessibilityService() {

    companion object {
        @Volatile
        var isServiceBound: Boolean = false
            internal set

        private val copyActionLabels = setOf(
            "复制", "复制链接", "复制链接地址", "复制主页链接", "复制分享链接", "复制口令",
            "复制文本", "复制文字", "复制内容", "复制地址", "复制网址", "复制图片", "复制代码",
            "复制全文", "复制全部", "复制到剪贴板", "一键复制", "拷贝", "拷贝链接",
            "複製", "複製連結", "複製文字", "複製內容", "複製網址", "複製圖片", "複製到剪貼簿", "拷貝",
            "copy", "copy link", "copy link address", "copy profile link", "copy share link",
            "copy text", "copy image", "copy address", "copy url", "copy code", "copy all", "copy to clipboard",
            "剪切", "剪下", "cut"
        )

        private val cnCopyActionPattern = Regex(
            "^(?:一键|一鍵)?(?:复制|複製|拷贝|拷貝)(?:.{0,8}(?:链接|連結|网址|網址|地址|口令|文本|文字|内容|內容|图片|圖片|代码|代碼|主页|主頁|分享|作品|视频|視頻|快手号|抖音号|微信号|账号|賬號|号|號|id|url|全文|全部|信息|标题|標題|到剪贴板|到剪貼簿))?$",
            RegexOption.IGNORE_CASE
        )

        private val cnShortCopyPrefix = Regex("^(?:复制|複製|拷贝|拷貝|剪切|剪下)")
        private val cnNonActionWords = Regex("功能|怎么|怎麼|如何|教程|说明|說明|吗|嗎|[?？]")
        private val enCopyActionPattern = Regex("\\b(?:copy|cut)\\b", RegexOption.IGNORE_CASE)

        private val copiedFeedback = Regex(
            "已(?:成功)?(?:复制|複製|拷贝|拷貝)|(?:复制|複製|拷贝|拷貝).{0,8}(?:成功|完成|到剪贴板|到剪貼簿)|\\bcopied\\b",
            RegexOption.IGNORE_CASE
        )

        private val keyboardPackageHints = listOf(
            "inputmethod", ".ime", "gboard", "sogou", "baidu.input", "iflytek", "wetype"
        )

        internal fun isCopyClickLabel(raw: String): Boolean {
            val trimmed = raw.trim()
            if (trimmed.isEmpty() || trimmed.length > 28) return false
            val lower = trimmed.lowercase(Locale.ROOT)
            if (lower in copyActionLabels) return true
            if (cnNonActionWords.containsMatchIn(lower)) return false
            if (cnCopyActionPattern.matches(trimmed)) return true
            if (trimmed.length <= 6 && cnShortCopyPrefix.containsMatchIn(trimmed)) return true
            if (enCopyActionPattern.containsMatchIn(lower) && !lower.contains("copyright")) return true
            return false
        }

        internal fun isCopiedFeedbackLabel(raw: String): Boolean {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) return false
            return copiedFeedback.containsMatchIn(trimmed)
        }
    }

    private val TAG = "ClipCascade_A11y"

    private val handler = Handler(Looper.getMainLooper())
    private var lastTriggerTime: Long? = null
    private val DEBOUNCE_DELAY_MS = 1000L // 1秒防抖，防止短时间多次触发

    // 延迟执行实际读取动作的 Runnable
    private val copyTriggerRunnable = Runnable {
        Log.i(TAG, "🟢 触发剪贴板同步检测流程...")
        startBackgroundService(ClipCascadeBackgroundService.ACTION_SYNC_CLIPBOARD_NOW)
    }

    override fun onServiceConnected() {
        super.onServiceConnected()
        isServiceBound = true
        Log.i(TAG, "🚀 ClipCascade 无障碍服务已启动")
        // 启动同步引擎即可；连接无障碍服务本身不是复制动作。
        startBackgroundService()
    }

    override fun onAccessibilityEvent(event: AccessibilityEvent?) {
        if (event == null) return

        val pkg = event.packageName?.toString().orEmpty()
        // 自身事件会造成回环；输入框、密码框和输入法键盘事件不能被当作复制按钮标签。
        if (pkg == packageName || event.isPassword ||
            event.className?.toString()?.endsWith("EditText") == true ||
            isKeyboardPackage(pkg)) {
            return
        }

        val labels = mutableListOf<String>()
        event.text.mapTo(labels) { it.toString().trim() }
        event.contentDescription?.toString()?.trim()?.takeIf { it.isNotEmpty() }?.let(labels::add)

        val isCopyEvent = when (event.eventType) {
            AccessibilityEvent.TYPE_VIEW_CLICKED -> {
                labels.any(::isCopyClickLabel) || matchesCopyFromSourceNode(event)
            }
            AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED,
            AccessibilityEvent.TYPE_ANNOUNCEMENT -> {
                labels.any(::isCopiedFeedbackLabel)
            }
            else -> false
        }
        if (isCopyEvent) {
            debounceAndTriggerCopy(isCopyAction = event.eventType == AccessibilityEvent.TYPE_VIEW_CLICKED)
        }
    }

    private fun isKeyboardPackage(pkg: String): Boolean {
        if (pkg.isBlank()) return false
        val lower = pkg.lowercase(Locale.ROOT)
        return keyboardPackageHints.any { lower.contains(it) }
    }

    /**
     * 国内 App（快手、抖音、微信等）的分享面板按钮常是图标+文字组合容器：
     * 点击事件可能落在 ImageView 或外层 LinearLayout 上导致 event.text 为空。
     * 在非编辑框节点上，做浅层子节点/小容器父节点检查以准确识别“复制链接”等按钮。
     */
    private fun matchesCopyFromSourceNode(event: AccessibilityEvent): Boolean {
        val source = try {
            event.source
        } catch (_: Exception) {
            null
        } ?: return false
        try {
            if (source.isPassword || source.isEditable ||
                source.className?.toString()?.endsWith("EditText") == true) {
                return false
            }
            if (nodeTreeHasCopyLabel(source, maxDepth = 2, budget = intArrayOf(8))) {
                return true
            }
            // 若点到的是纯图标（自身无文本、无子节点），检查紧邻父容器的同级文字（例如图标下方的“复制链接”）
            val ownHasLabel = !source.text.isNullOrBlank() || !source.contentDescription.isNullOrBlank()
            if (!ownHasLabel && source.childCount == 0) {
                val parent = source.parent
                if (parent != null) {
                    try {
                        if (!parent.isEditable && !parent.isPassword && parent.childCount in 1..4) {
                            return nodeTreeHasCopyLabel(parent, maxDepth = 1, budget = intArrayOf(5))
                        }
                    } finally {
                        safeRecycle(parent)
                    }
                }
            }
            return false
        } catch (_: Exception) {
            return false
        } finally {
            safeRecycle(source)
        }
    }

    private fun nodeTreeHasCopyLabel(
        node: AccessibilityNodeInfo,
        maxDepth: Int,
        budget: IntArray
    ): Boolean {
        if (budget[0] <= 0) return false
        budget[0]--
        if (node.isPassword || node.isEditable) return false
        val text = node.text?.toString().orEmpty()
        val desc = node.contentDescription?.toString().orEmpty()
        if (isCopyClickLabel(text) || isCopyClickLabel(desc)) {
            return true
        }
        if (maxDepth <= 0) return false
        val count = minOf(node.childCount, 6)
        for (i in 0 until count) {
            if (budget[0] <= 0) break
            val child = node.getChild(i) ?: continue
            try {
                if (nodeTreeHasCopyLabel(child, maxDepth - 1, budget)) {
                    return true
                }
            } finally {
                safeRecycle(child)
            }
        }
        return false
    }

    @Suppress("DEPRECATION")
    private fun safeRecycle(node: AccessibilityNodeInfo) {
        try {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                node.recycle()
            }
        } catch (_: Exception) {
        }
    }

    /**
     * 防抖触发器：过滤高频连续事件，降低功耗
     */
    private fun debounceAndTriggerCopy(isCopyAction: Boolean) {
        val currentTime = SystemClock.uptimeMillis()
        val previousTrigger = lastTriggerTime
        
        // 忽略同一次复制随后发出的 Toast；新的明确复制动作仍须读取最新内容。
        if (!isCopyAction && previousTrigger != null && currentTime - previousTrigger < DEBOUNCE_DELAY_MS) {
            return
        }

        lastTriggerTime = currentTime
        
        // 移除之前还在等待中的任务
        handler.removeCallbacks(copyTriggerRunnable)
        
        // Toast/系统提示弹出时剪贴板通常已写入完毕，60ms 即触发；
        // 按钮点击留 150ms 等待目标 App 写入剪贴板，兼顾响应速度与稳定性。
        val delayMs = if (isCopyAction) 150L else 60L
        handler.postDelayed(copyTriggerRunnable, delayMs)
    }

    override fun onInterrupt() {
        Log.i(TAG, "⏸️ 无障碍服务被中断")
        handler.removeCallbacks(copyTriggerRunnable)
    }

    override fun onUnbind(intent: Intent?): Boolean {
        Log.i(TAG, "🛑 无障碍服务正在解绑")
        isServiceBound = false
        handler.removeCallbacks(copyTriggerRunnable)
        return super.onUnbind(intent)
    }

    override fun onDestroy() {
        isServiceBound = false
        handler.removeCallbacks(copyTriggerRunnable)
        super.onDestroy()
    }

    private fun startBackgroundService(action: String? = null) {
        val intent = Intent(this, ClipCascadeBackgroundService::class.java).apply {
            this.action = action
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(intent)
        } else {
            startService(intent)
        }
    }
}
