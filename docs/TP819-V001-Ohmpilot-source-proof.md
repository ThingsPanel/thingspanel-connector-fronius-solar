# TP819 V001 — Ohmpilot 遥测缺口的精确复用证明（仅测试）

原任务 meter/fronius-ohmpilot + meter/fronius-solarapi-v1，免费、只需核对/复用，不新建仓。已有 ThingsPanel/thingspanel-connector-fronius-solar main ea023d955df96ebd1126ff86667556506ae8489f，实际资源中心1.0.0已批准，V001核对已完成但现有 runtime 只有 Body.Data.Site。最新认证 GitHub repo PR 列表空、org Ohmpilot PR 搜索0，无已知重复。此独立 checkout 仅新增 test-only proof 和移交文档，原 readSite/Discover/Collect/http/runtime/license 代码字节不变；无 PR、远程、镜像、市场或实机变更。

## 原厂文档与原任务的两个命名空间（不可混用）

- [Fronius 官方 Solar API](https://www.fronius.com/en/help-center/solar-energy/products/monitoring-control/solutions/open-interfaces/fronius-solar-api-json-) 描述开放本地 REST GET；业主正常授权并启用 Solar API（默认关闭的机型需业主设置），批准独立局域网目的地；不使用公网裸 HTTP 或替代认证。原厂 [Solar API V1 Operating Instructions 42,0410,2012,EN rev021-15052025](https://www.fronius.au/~/downloads/Solar%20Energy/Operating%20Instructions/42%2C0410%2C2012.pdf#page=62) 的网页检索源确实为 PDF、正文可读，实际本机下载被重定向为 HTML，partner mirror当地TLS失败；不伪造 PDF本地SHA。§4.10 pp61–64 和 §4.11 pp67–71 明确：
  1. 原任务 [EVCC pinned meter YAML](https://github.com/evcc-io/evcc/blob/458a0261dd771587cf944ce4dc2971eade9f9942/templates/definition/meter/fronius-ohmpilot.yaml) 是 GET /solar_api/v1/GetPowerFlowRealtimeData.fcgi，Body.Data.Smartloads.Ohmpilots.<ComponentId>.P_AC_Total（W）、Temperature（°C）及 State；PowerFlowVersion10+，早期 Non Hybrid 3.8.1-1/Hybrid1.6.1-1，GEN24/Tauro/Verto可现此对象但可能为空；仅指定经典 Ohmpilot component，不能推定所有逆变器/所有固件/当前组件一定存在。在原始 source 的 temperature 被写进 soc 且 null→0，本候选明确修正语义：独立温度 °C，不叫SOC；真实数值0保留，缺失/空值无读数，不借站点总负载或另一个组件。
  2. 独立较详细 GET /solar_api/v1/GetOhmPilotRealtimeData.cgi?Scope=Device&DeviceId=指定0–65535。平台 availability：Hybrid 1.6.1-4，Non Hybrid 3.8.1-4，GEN24/Tauro/Verto 1.13；此为代理平台版本，不是所有 Ohmpilot 硬件兼容承诺。Device response Head.RequestArguments.DeviceClass=OhmPilot、Scope=Device、DeviceId精确匹配，Body.Data.Details有厂牌、Model、Serial、Software、Hardware；文档示例Model Ohmpilot / Hardware3 / Software1.0.19-1，不宣称完整兼容矩阵，真实型号固件需业主 commissioning 确认；测试只用伪造序号和示例格式。PowerReal_PAC_Sum 是实际耗电功率 W、Temperature_Channel_1 是传感器 °C，缺/停用通道可能不出现；CodeOfState 0–5独立状态，不解释故障为功率=0或物理断电。CodeOfError 为独立可选诊断，不据此派生新任务指标。GetPowerFlow ComponentId 可以大于65535，不能与 dedicated DeviceId相等/自动转换；没有本机实际硬件对应关系。
  3. 原厂 rev021 区分 PowerFlowVersion13 的 OhmpilotEcos（两个温度/两套状态）与经典 Ohmpilots；Eco及全部逆变器控制、变更功率/温度控制/boost命令均排除。

## 已执行的 test-only proof

严格仅 loopback httptest HTTP，使用现有 endpoint/withPath/getJSON（GET/no redirect）；两个显式模式拆开读，PowerFlow ComponentId 和 DeviceId范围/构造分别核对；错误设备/厂牌或Model、serial/firmware/hardware更改、错误Scope/Class/ID/Status/时间格式/flow版本/未知State拒绝。多组件 fixture 只取指定classic ID，不错误选 Eco 或其他ID；实际旧 Collect 回读保留站点 PV/load，未多发Ohmpilot。两独立字段分别保留 0，缺失/null不补值；状态-only允许诊断但无数值，fault/warning等既有状态如实输出，不宣称健康；flow string state 与 device integer code字段名称独立，温度不SOC。实际全包Go race六组PASS、Go vet PASS、0 skip；无生产SDK或设备绑定/读取实机行为。当前 getJSON 复用原stock JSON parser，生产 owner 仍应额外明确来源/duplicate-key、bounded payload和严格回放/idempotency/时间语义，不能将此 proof 当 security/stock acceptance。

## 给现有 Fronius owner 的最小功能选项

保留所有已有站点 PowerFlow/绑定，增加显式 opt-in classic Ohmpilot 单组件 profile（原任务优先 PowerFlow path，显式 source_id + ComponentId，不自动发现/猜取第一项）；独立模式如果需要 model/firmware证明，按业主已确认 DeviceId+identity 单独请求并拒绝不匹配，不将两 ID 名称当别名或自动回退。只发布功率W、温度°C、源状态/时间；不能假设未连接温度传感器，也不写控制。运行时须已验证实际安装/授权本地 egress（非公开扫描）、绑定凭据和数据读取归属，现有 site 模式未设 opt-in 行为完全不变。保持同一 Git 仓/plugin ID，版本由owner正常升级。正式 stock1.4.10/原版目标 Linux actual simulator lifecycle、独立读回和 signed installer 入目录（此前 V reuse 审核五项都未在当前95条目录）、实际真机另验。此次仅源级证据，未进行平台/真机/发布，不申请新仓或 PR。
