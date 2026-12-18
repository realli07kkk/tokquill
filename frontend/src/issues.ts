// 用户可见的来源告警与扫描结果文案。未知代码返回空字符串，由调用方决定是否显示通用提示。
const messages: Record<string, string> = {
  // 来源与授权状态
  APPROVAL_REQUIRED: '等待授权所示目录，授权后才会开始采集。',
  UNTRUSTED_PLUGIN: '插件未受信任，请重新导入并确认信任。',
  MISSING_AGENT: '未找到对应的 Agent 或插件，请重新导入或检查安装。',
  CONFIG_CHANGED: '设置已被修改，请刷新后重试。',
  CONFIG_INVALID: '配置无效，请检查版本和文件权限。',
  NO_DEFAULT_DIR: '默认目录不可用，请手动选择目录。',
  SOURCE_DENIED: '无法访问目录，请更换路径或检查目录权限。',
  ROOT_DENIED: '无权访问所选目录，请检查权限。',
  ROOT_OVERLAP: '目录重复、嵌套或受保护，请核对授权范围。',

  // 来源扫描与解析
  PARTIAL_SCAN: '部分记录未完成采集，统计可能不完整。',
  PARTIAL_USAGE: '部分记录的用量不完整，未计入或用已知小计。',
  MALFORMED_RECORD: '部分记录损坏或字段非法，已跳过。',
  UNKNOWN_MODEL: '部分记录的模型名缺失或无效，已保留事件但未标注模型。',
  RESET_BASELINE: '检测到快照基线重置，部分增量未计入。',
  INHERITED_PREFIX: '已忽略分叉会话继承的历史前缀。',
  SKIPPED_METADATA: '已跳过非计量或元数据记录。',
  AMBIGUOUS_ID: '部分记录缺少可靠身份，无法安全去重，已跳过。',
  UNSUPPORTED_SOURCE: '目录格式不兼容或版本过新，当前无法读取。',
  SOURCE_CHANGED: '来源文件正在更新，下次扫描将重试。',
  BAD_FORMAT: '来源文件损坏或格式不受支持，无法读取。',
  RESOURCE_LIMIT: '来源数据超过资源上限，已停止读取该位置。',
  IO_ERROR: '读取来源文件失败，请检查目录权限或重试。',
  INCOMPATIBLE_STATE: '采集进度与当前版本不兼容，请重建进度。',
  INTERRUPTED: '扫描被中断，下次扫描将继续。',
  CANCELLED: '扫描已取消，已提交的记录将保留。',

  // 插件与宿主错误
  PLUGIN_TIMEOUT: '插件运行超时，请重试或检查插件。',
  PLUGIN_EXIT: '插件异常退出，请检查插件版本或重新导入。',
  CONNECTION_LOST: '与插件的连接中断，请重新扫描。',
  ADAPTER_FAILED: '来源适配器运行失败，请重新扫描或查看诊断。',
  PROTOCOL_ERROR: '数据格式不符合协议，无法解析。',
  NUMERIC_OVERFLOW: '用量数值超出可表示范围，已跳过该记录。',
  STALE_CHECKPOINT: '采集进度已过期，请重新扫描。',
  INVALID_CURSOR: '分页位置已失效，请刷新列表。',
  INVALID_ARGUMENT: '请求参数无效，请刷新后重试。',
  INCOMPATIBLE_VERSION: '版本或数据库结构不兼容，请检查更新。',
  BUSY: '工作区忙，请稍后重试。',
  LOCK_TIMEOUT: '等待工作区超时，请稍后重试。',
  STORAGE_ERROR: '本地数据库操作失败，请检查磁盘空间和权限。',
  EVENT_CONFLICT: '同一事件出现不同内容，已拒绝该批次。',
  BINDING_CONFLICT: '耗时关联信息冲突，已拒绝该批次。',
  INTERNAL: '内部错误，请重试或查看诊断。',
  WORKER_STOPPED: '后台服务已停止，请重新打开应用。',
  DESKTOP_UNAVAILABLE: '桌面窗口不可用，请重新启动应用。',
}

/** 将受控错误码转换为中文说明；未知代码返回空字符串，不暴露原始代码。 */
export function issueMessage(code: string): string {
  return Object.prototype.hasOwnProperty.call(messages, code) ? messages[code] : ''
}

/** 结合来源 Agent 的专属说明（如 Antigravity 旧版 .pb 会话）。 */
export function agentIssueMessage(agentId: string, code: string): string {
  if (agentId === 'builtin.antigravity') {
    if (code === 'PARTIAL_SCAN') return '已读取会话数据库，旧版 .pb 会话未计入。'
    if (code === 'UNSUPPORTED_SOURCE') return '请选择含会话数据库的 conversations 目录。旧版 .pb 文件暂不支持。'
  }
  return issueMessage(code)
}
