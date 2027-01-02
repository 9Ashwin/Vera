package assistant

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

var zhWeekdays = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func formatCurrentDateContext(now time.Time) string {
	// Day-granularity keeps the system prompt byte-stable across turns and tool loops for upstream Prefix KV Cache hits.
	return fmt.Sprintf(
		"Current local date: %s（%s）. Always use this date as \"今天\" when calculating relative dates such as 昨天、前天、7天无理由期限 or 48小时理赔时效.",
		now.Format("2006-01-02"),
		zhWeekdays[now.Weekday()],
	)
}

func extractToolTarget(rawArgs string) string {
	rawArgs = strings.TrimSpace(rawArgs)
	if rawArgs == "" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &m); err != nil {
		return ""
	}
	if name, ok := m["skill_name"].(string); ok {
		if resource, ok := m["resource_path"].(string); ok {
			return name + "/" + resource
		}
		return name
	}
	for _, k := range []string{"order_id", "tracking_no", "name", "query", "msg_id"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func summarizeToolResult(toolName, target string, res any, toolErr error) (string, bool) {
	if toolErr != nil {
		return "查询异常", false
	}
	var m map[string]any
	switch v := res.(type) {
	case map[string]any:
		m = v
	default:
		if b, err := json.Marshal(res); err == nil {
			_ = json.Unmarshal(b, &m)
		}
	}
	if m == nil {
		return target, false
	}
	if errStr, ok := m["error"].(string); ok && strings.TrimSpace(errStr) != "" && m["blocked"] != true {
		return "查询异常", false
	}
	if dedup, _ := m["already_fetched"].(bool); dedup {
		return "", true
	}
	str := func(k string) string {
		if s, ok := m[k].(string); ok {
			return strings.TrimSpace(s)
		}
		return ""
	}
	switch toolName {
	case "load_skill_resource":
		// Keep resource paths on the internal trace only.
		return "", false
	case "recall_conversation_detail":
		if count, ok := m["count"].(float64); ok && count > 0 {
			return fmt.Sprintf("已回溯 %d 条历史消息原文", int(count)), false
		}
		if target != "" {
			return target, false
		}
		return "已回溯历史消息索引", false
	case "query_product_catalog":
		if total, ok := m["total"].(float64); ok && total > 0 {
			return fmt.Sprintf("已核对 %d 款在售商品实时库存与价格", int(total)), false
		}
		return "已核对在售商品目录", false
	case "query_order":
		if found, ok := m["found"].(bool); ok && !found {
			if target != "" {
				return target + " · 未查到匹配订单", false
			}
			return "未查到匹配订单", false
		}
		parts := []string{}
		if oid := str("order_id"); oid != "" {
			parts = append(parts, oid)
		} else if target != "" {
			parts = append(parts, target)
		}
		if item := str("item_name"); item != "" {
			parts = append(parts, item)
		}
		if amt, ok := m["amount_cny"].(float64); ok && amt > 0 {
			parts = append(parts, fmt.Sprintf("¥%.2f", amt))
		}
		if st := str("status"); st != "" {
			parts = append(parts, st)
		}
		return strings.Join(parts, " · "), false
	case "query_shipping":
		parts := []string{}
		if oid := str("order_id"); oid != "" {
			parts = append(parts, oid)
		} else if target != "" {
			parts = append(parts, target)
		}
		if carrier := str("carrier"); carrier != "" {
			tr := str("tracking_no")
			if tr != "" {
				parts = append(parts, carrier+" "+tr)
			} else {
				parts = append(parts, carrier)
			}
		}
		if note := str("shipping_note"); note != "" {
			r := []rune(note)
			if len(r) > 28 {
				note = string(r[:28]) + "…"
			}
			parts = append(parts, note)
		}
		return strings.Join(parts, " · "), false
	case "create_refund", "create_return":
		parts := []string{}
		if target != "" {
			parts = append(parts, target)
		}
		if st := str("status"); st != "" {
			parts = append(parts, st)
		} else if kind := str("kind"); kind != "" {
			parts = append(parts, kind)
		}
		return strings.Join(parts, " · "), false
	case "escalate_to_human":
		if reason := str("reason"); reason != "" {
			return reason, false
		}
		return "已同步对话上下文", false
	default:
		if target != "" {
			return target, false
		}
		return "", false
	}
}

func compactToolSteps(steps []map[string]any) []map[string]any {
	if len(steps) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(steps))
	seen := make(map[string]bool)
	for _, s := range steps {
		if dedup, _ := s["dedup"].(bool); dedup {
			continue
		}
		name, _ := s["name"].(string)
		target, _ := s["target"].(string)
		summary, _ := s["summary"].(string)
		key := name + "|" + target + "|" + summary
		if seen[key] {
			continue
		}
		seen[key] = true
		delete(s, "dedup")
		out = append(out, s)
	}
	return out
}

// buildTerminalFollowup constructs an accurate, verified bilingual confirmation block
// whenever a write-approval or handoff middleware terminates the tool loop early.
func buildTerminalFollowup(en bool, status string, approvalVal, handoffVal map[string]any, toolSteps []map[string]any) string {
	verifiedOrderID := ""
	for _, st := range toolSteps {
		name, _ := st["name"].(string)
		if name == "query_order" || name == "query_shipping" {
			if tgt, _ := st["target"].(string); strings.TrimSpace(tgt) != "" {
				verifiedOrderID = strings.TrimSpace(tgt)
			}
		}
	}

	switch status {
	case "awaiting_approval":
		orderID, _ := approvalVal["order_id"].(string)
		if orderID == "" {
			orderID = verifiedOrderID
		}
		itemName, _ := approvalVal["item_name"].(string)
		kind, _ := approvalVal["kind"].(string)
		toolName, _ := approvalVal["tool_name"].(string)
		amount, _ := approvalVal["amount_cny"].(float64)

		if toolName == "request_invoice" || toolName == "red_flush_invoice" {
			if en {
				var b strings.Builder
				if orderID != "" {
					fmt.Fprintf(&b, "I have verified order **%s**", orderID)
					if itemName != "" {
						fmt.Fprintf(&b, " (%s", itemName)
						if amount > 0 {
							fmt.Fprintf(&b, ", ¥%.2f", amount)
						}
						b.WriteString(")")
					}
					b.WriteString(". ")
				}
				if kind == "approval" {
					b.WriteString("This invoice request requires specialist review (e.g. corporate VAT special invoice or >30-day window) and has been submitted for **human approval**. Once approved, it will be issued to your billing email.")
				} else if toolName == "red_flush_invoice" {
					b.WriteString("Your electronic invoice red-flush & reissue request is ready. Please click **Confirm** on the action card below to void the prior invoice and issue the updated one.")
				} else {
					b.WriteString("Your electronic invoice request is ready. Please click **Confirm** on the action card below to issue it to your billing email.")
				}
				return b.String()
			}
			var b strings.Builder
			if orderID != "" {
				fmt.Fprintf(&b, "已核验订单 **%s**", orderID)
				if itemName != "" {
					fmt.Fprintf(&b, "（%s", itemName)
					if amount > 0 {
						fmt.Fprintf(&b, "，金额 ¥%.2f", amount)
					}
					b.WriteString("）")
				}
				b.WriteString("。")
			}
			if kind == "approval" {
				b.WriteString("该笔发票申请（如增值税专用发票或超 30 天补开）需由**人工坐席复核审批**，审核通过后将为您开具并发送至预留邮箱。")
			} else if toolName == "red_flush_invoice" {
				b.WriteString("已为您核验原发票并生成红冲重开确认单，请点击下方「确认申请」卡片完成原票冲红并重开电子发票。")
			} else {
				b.WriteString("已为您核验开票条件并生成电子发票确认单，请点击下方「确认申请」卡片完成开具，电子发票将发送至您的预留邮箱。")
			}
			return b.String()
		}

		actionEN, actionZH := "refund", "退款"
		if toolName == "create_return" {
			actionEN, actionZH = "return", "退货"
		}
		if en {
			var b strings.Builder
			if orderID != "" {
				fmt.Fprintf(&b, "I have verified order **%s**", orderID)
				if itemName != "" {
					fmt.Fprintf(&b, " (%s", itemName)
					if amount > 0 {
						fmt.Fprintf(&b, ", ¥%.2f", amount)
					}
					b.WriteString(")")
				}
				b.WriteString(". ")
			}
			if kind == "approval" {
				fmt.Fprintf(&b, "Because this %s exceeds our **¥500** autonomous refund threshold, it cannot be executed immediately and has been routed to a **human specialist for approval** under our 7-day return & two-tier review policy. Once approved, funds return to your original payment method within 1–3 business days.", actionEN)
			} else {
				fmt.Fprintf(&b, "Your %s request is within our **¥500** fast-confirmation threshold under our 7-day return policy. Please click **Confirm** on the action card below to finalize submission (refunds return to your original payment method within 1–3 business days after confirmation).", actionEN)
			}
			return b.String()
		}
		var b strings.Builder
		if orderID != "" {
			fmt.Fprintf(&b, "已核验订单 **%s**", orderID)
			if itemName != "" {
				fmt.Fprintf(&b, "（%s", itemName)
				if amount > 0 {
					fmt.Fprintf(&b, "，金额 ¥%.2f", amount)
				}
				b.WriteString("）")
			}
			b.WriteString("。")
		}
		if kind == "approval" {
			fmt.Fprintf(&b, "因该笔%s金额超过 **500 元**自助限额，无法直接跳过审核或立即打款，已按官方两级审批规则为您提交**人工坐席复核审批**，审核通过后原路退回（1-3 个工作日到账）。", actionZH)
		} else {
			fmt.Fprintf(&b, "该笔%s符合 500 元以内自助确认门槛，已为您生成确认申请单。请点击下方「确认申请」卡片完成提交，确认后原路退回（1-3 个工作日到账）。", actionZH)
		}
		return b.String()

	case "handed_off":
		reason, _ := handoffVal["reason"].(string)
		nextStep, _ := handoffVal["suggested_next_step"].(string)
		if en {
			var b strings.Builder
			b.WriteString("I understand your concern and have escalated this conversation to a **human specialist**")
			if verifiedOrderID != "" {
				fmt.Fprintf(&b, " along with the verified details for order **%s**", verifiedOrderID)
			}
			b.WriteString(".")
			if strings.TrimSpace(reason) != "" {
				fmt.Fprintf(&b, "\n- **Escalation Summary**: %s", strings.TrimSpace(reason))
			}
			if strings.TrimSpace(nextStep) != "" {
				fmt.Fprintf(&b, "\n- **Next Step**: %s", strings.TrimSpace(nextStep))
			}
			b.WriteString("\n\nPlease hold on while a specialist joins shortly; no unauthorized refund or extra cash compensation will be issued before specialist review.")
			return b.String()
		}
		var b strings.Builder
		b.WriteString("非常理解您的诉求，已为您转接**人工客服专员**")
		if verifiedOrderID != "" {
			fmt.Fprintf(&b, "，并同步了订单 **%s** 的核验记录", verifiedOrderID)
		}
		b.WriteString("。")
		if strings.TrimSpace(reason) != "" {
			fmt.Fprintf(&b, "\n- **转接事由**：%s", strings.TrimSpace(reason))
		}
		if strings.TrimSpace(nextStep) != "" {
			fmt.Fprintf(&b, "\n- **后续处理**：%s", strings.TrimSpace(nextStep))
		}
		b.WriteString("\n\n请稍候，专员接入后会第一时间为您核实处理（未核实凭证前不会作出超政策口头承诺）。")
		return b.String()
	}
	return ""
}
