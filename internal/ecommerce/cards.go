package ecommerce

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
)

// CardAction represents a whitelisted interactive button attached to a structured UI card.
type CardAction struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	ActionURI string `json:"action_uri"` // e.g. action://prompt/trace-parcel
	Prompt    string `json:"prompt"`
	Variant   string `json:"variant,omitempty"` // primary | secondary
}

// LogisticsCheckpoint is one milestone inside a logistics_timeline card.
type LogisticsCheckpoint struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Time   string `json:"time,omitempty"`
	State  string `json:"state"` // done | current | warning
}

// AfterSalesOption is one selectable resolution card inside an after_sales_options card.
type AfterSalesOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Badge       string `json:"badge,omitempty"`
	ActionURI   string `json:"action_uri,omitempty"`
	Prompt      string `json:"prompt"`
}

// AfterSalesOptionList accepts standard []AfterSalesOption payloads as well as
// stringified JSON arrays/objects, arrays of plain labels, or plain prose strings
// occasionally emitted by smaller LLMs (falling back cleanly to built-in defaults).
type AfterSalesOptionList []AfterSalesOption

// UnmarshalJSON parses flexible LLM-supplied after-sales option shapes without failing tool calls.
func (l *AfterSalesOptionList) UnmarshalJSON(data []byte) error {
	opts, err := unmarshalAfterSalesOptions(data, 0)
	if err != nil {
		return err
	}
	*l = opts
	return nil
}

func unmarshalAfterSalesOptions(data []byte, depth int) ([]AfterSalesOption, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}

	switch trimmed[0] {
	case '[':
		var objs []AfterSalesOption
		if err := json.Unmarshal(trimmed, &objs); err == nil {
			return filterNonEmptyAfterSalesOptions(objs), nil
		}
		var rawItems []json.RawMessage
		if err := json.Unmarshal(trimmed, &rawItems); err != nil {
			return nil, nil
		}
		out := make([]AfterSalesOption, 0, len(rawItems))
		for _, rawItem := range rawItems {
			item := bytes.TrimSpace(rawItem)
			if len(item) == 0 || bytes.Equal(item, []byte("null")) {
				continue
			}
			switch item[0] {
			case '"':
				var s string
				if err := json.Unmarshal(item, &s); err != nil {
					continue
				}
				s = strings.TrimSpace(s)
				if s == "" {
					continue
				}
				if depth < 2 && strings.HasPrefix(s, "{") {
					var opt AfterSalesOption
					if err := json.Unmarshal([]byte(s), &opt); err == nil && hasAfterSalesOptionContent(opt) {
						out = append(out, opt)
						continue
					}
				}
				out = append(out, AfterSalesOption{Label: s, Prompt: s})
			case '{':
				var opt AfterSalesOption
				if err := json.Unmarshal(item, &opt); err == nil && hasAfterSalesOptionContent(opt) {
					out = append(out, opt)
				}
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil

	case '{':
		var opt AfterSalesOption
		if err := json.Unmarshal(trimmed, &opt); err == nil && hasAfterSalesOptionContent(opt) {
			return []AfterSalesOption{opt}, nil
		}
		return nil, nil

	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil, err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, nil
		}
		if depth < 2 && (strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") || strings.HasPrefix(s, `"`)) {
			parsed, err := unmarshalAfterSalesOptions([]byte(s), depth+1)
			if err != nil {
				return nil, nil
			}
			return parsed, nil
		}
		// Plain prose / delimiter strings fall back to nil so AfterSalesOptionsCardPayload renders clean defaults.
		return nil, nil

	default:
		return nil, nil
	}
}

func hasAfterSalesOptionContent(opt AfterSalesOption) bool {
	return strings.TrimSpace(opt.Label) != "" || strings.TrimSpace(opt.Prompt) != ""
}

func filterNonEmptyAfterSalesOptions(opts []AfterSalesOption) []AfterSalesOption {
	out := make([]AfterSalesOption, 0, len(opts))
	for _, opt := range opts {
		if hasAfterSalesOptionContent(opt) {
			out = append(out, opt)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// LogisticsTimelineCardPayload builds a structured logistics_timeline UI card from an order and shipping status map.
func LogisticsTimelineCardPayload(ord Order, shipping map[string]any) map[string]any {
	carrier := cmp.Or(fmt.Sprint(shipping["carrier"]), ord.Carrier, "官方承运商")
	if carrier == "<nil>" {
		carrier = cmp.Or(ord.Carrier, "官方承运商")
	}
	trackingNo := cmp.Or(fmt.Sprint(shipping["tracking_no"]), ord.TrackingNo)
	if trackingNo == "<nil>" {
		trackingNo = ord.TrackingNo
	}
	note := cmp.Or(fmt.Sprint(shipping["shipping_note"]), ord.ShippingNote)
	if note == "<nil>" {
		note = ord.ShippingNote
	}
	status := cmp.Or(ord.Status, "in_transit")

	isAnomaly := strings.Contains(note, "滞留") || strings.Contains(note, "延迟") || strings.Contains(note, "延误") || strings.Contains(note, "异常") || strings.Contains(strings.ToLower(note), "delay") || status == "shipping_exception" || ord.FulfillmentState == "fulfillment_uncertain"

	checkpoints := []LogisticsCheckpoint{
		{
			Title:  "商家已发货",
			Detail: fmt.Sprintf("%s 已揽收（运单号 %s）", carrier, cmp.Or(trackingNo, "-")),
			State:  "done",
		},
	}

	switch {
	case ord.FulfillmentState == "fulfillment_uncertain":
		checkpoints = []LogisticsCheckpoint{
			{
				Title:  "支付网关已确认扣款",
				Detail: "实付款已成功记录，正在等待仓库出库回执确认",
				State:  "done",
			},
			{
				Title:  "出库履约确认超时",
				Detail: cmp.Or(note, "仓库出库回执确认超时，待系统或人工核对库存占用（请勿重复下单/付款）"),
				State:  "warning",
			},
		}
	case status == "delivered" || status == "refunded" || status == "return_requested":
		checkpoints = append(checkpoints,
			LogisticsCheckpoint{
				Title:  "干线运输完成",
				Detail: "包裹已抵达目的地派送网点",
				State:  "done",
			},
			LogisticsCheckpoint{
				Title:  "已签收",
				Detail: cmp.Or(note, "包裹已完成签收"),
				State:  "current",
			},
		)
	default:
		curState := "current"
		curTitle := "运输中"
		if isAnomaly {
			curState = "warning"
			curTitle = "物流异常预警"
		}
		checkpoints = append(checkpoints, LogisticsCheckpoint{
			Title:  curTitle,
			Detail: cmp.Or(note, "包裹正在干线运输中"),
			State:  curState,
		})
	}

	actions := []CardAction{
		{
			ID:        "trace-parcel",
			Label:     "加急催派物流",
			ActionURI: "action://prompt/trace-parcel",
			Prompt:    fmt.Sprintf("请帮我加急催派订单 %s（运单号 %s），并同步最新进展。", ord.OrderID, cmp.Or(trackingNo, "-")),
			Variant:   "primary",
		},
		{
			ID:        "damaged-claim",
			Label:     "破损/少件理赔",
			ActionURI: "action://prompt/damaged-claim",
			Prompt:    fmt.Sprintf("我的订单 %s 包裹异常或商品破损，请提供可选售后方案。", ord.OrderID),
			Variant:   "secondary",
		},
	}

	out := map[string]any{
		"type":              "logistics_timeline",
		"order_id":          ord.OrderID,
		"item_name":         ord.ItemName,
		"carrier":           carrier,
		"tracking_no":       trackingNo,
		"status":            status,
		"fulfillment_state": ord.FulfillmentState,
		"anomaly":           isAnomaly,
		"summary":           note,
		"checkpoints":       checkpoints,
		"actions":           actions,
	}
	if parcels, ok := shipping["parcels"]; ok && parcels != nil {
		out["parcels"] = parcels
	} else if len(ord.Parcels) > 0 {
		out["parcels"] = ord.Parcels
	}
	return out
}

// AfterSalesOptionsCardPayload builds an interactive after_sales_options UI card for a verified order.
func AfterSalesOptionsCardPayload(ord Order, title, subtitle string, options []AfterSalesOption) map[string]any {
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("订单 %s 可选售后方案", ord.OrderID)
	}
	paidVal := ActualPaidCNY(ord)
	if strings.TrimSpace(subtitle) == "" {
		subtitle = fmt.Sprintf("%s · 实付 ¥%.2f（点击方案后将按平台审批规则办理）", ord.ItemName, paidVal)
	}
	if len(options) == 0 {
		refundBadge := "自助快速确认"
		if paidVal > 500 {
			refundBadge = "专员加急审批"
		}
		options = []AfterSalesOption{
			{
				ID:          "return-refund",
				Label:       "退货退款",
				Description: "寄回商品后原路退回货款，含运费险首重补贴（最高 12 元）",
				Badge:       refundBadge,
				ActionURI:   "action://prompt/return-refund",
				Prompt:      fmt.Sprintf("我选择对订单 %s 办理退货退款，请帮我发起申请。", ord.OrderID),
			},
			{
				ID:          "refund-only",
				Label:       "申请退款",
				Description: "如商品存在质量破损或未收到货，按核验结果办理全额/部分退款",
				Badge:       refundBadge,
				ActionURI:   "action://prompt/refund-only",
				Prompt:      fmt.Sprintf("我选择对订单 %s 申请退款（原因：商品售后问题），请帮我发起退款流程。", ord.OrderID),
			},
			{
				ID:          "human-specialist",
				Label:       "联系售后专员定制方案",
				Description: "换货、补发配件或特殊理赔可一键转接人工专席处理",
				Badge:       "人工专席",
				ActionURI:   "action://handoff/after-sales",
				Prompt:      fmt.Sprintf("我想转人工客服处理订单 %s 的定制售后方案。", ord.OrderID),
			},
		}
	} else {
		for i := range options {
			options[i].Label = strings.TrimSpace(options[i].Label)
			options[i].Prompt = strings.TrimSpace(options[i].Prompt)
			if options[i].ID == "" {
				options[i].ID = fmt.Sprintf("opt-%d", i+1)
			}
			if options[i].Label == "" {
				options[i].Label = cmp.Or(options[i].Prompt, options[i].ID)
			}
			if options[i].Prompt == "" {
				options[i].Prompt = fmt.Sprintf("我选择对订单 %s 办理%s，请帮我处理。", ord.OrderID, options[i].Label)
			}
			if options[i].ActionURI == "" {
				options[i].ActionURI = "action://prompt/" + options[i].ID
			}
		}
	}

	return map[string]any{
		"type":       "after_sales_options",
		"order_id":   ord.OrderID,
		"item_name":  ord.ItemName,
		"amount_cny": ord.AmountCNY,
		"title":      title,
		"subtitle":   subtitle,
		"options":    options,
	}
}
