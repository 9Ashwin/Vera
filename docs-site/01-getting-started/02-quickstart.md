# 5 分钟本地部署与体验

## 前置条件

- **Go** `>= 1.26`（`Makefile` 自动设置 `GOTOOLCHAIN=auto`）
- **Node.js** `>= 22` + **pnpm** `>= 10`
- **Docker**（用于启动 PostgreSQL 17 ParadeDB/pgvector 与 Redis 7）

## 第一步：启动基础设施

```bash
git clone https://github.com/9Ashwin/Vera.git
cd Vera
make up
```

`make up` 会拉起：
- **PostgreSQL 17（ParadeDB + `pgvector`）**：默认监听 `127.0.0.1:5433`
- **Redis 7**：默认监听 `127.0.0.1:6380`

## 第二步：配置环境变量

```bash
cp .env.example .env
```

按需填写 `.env`（**不填任何 LLM Key 也可以运行初始化演示数据体验全部界面**）：

```dotenv
# 1. 对话模型（支持 openai_completions / openai_responses / anthropic / gemini）
LLM_PROVIDER=openai_completions
LLM_BASE_URL=https://api.openai.com/v1
LLM_API_KEY=sk-your-chat-key
LLM_PRIMARY_MODEL=gpt-4o-mini
LLM_FAST_MODEL=gpt-4o-mini

# 2. 独立向量与重排模型（推荐硅基流动 BAAI/bge-m3 + bge-reranker-v2-m3）
LLM_EMBED_BASE_URL=https://api.siliconflow.cn/v1
LLM_EMBED_API_KEY=sk-your-embed-key
LLM_EMBEDDING_MODEL=BAAI/bge-m3
LLM_RERANK_MODEL=BAAI/bge-reranker-v2-m3

# 3. 首次启动自动写入中英文体验初始化数据（仅空库生效，幂等安全）
SEED_DEMO_DATA=true
```

## 第三步：启动服务

```bash
# 终端 1：启动参考电商微服务（订单/物流/退款/退货，HMAC 鉴权）
make dev-commerce

# 终端 2：启动 Vera Go API（自动执行数据库迁移 000001..000015 + 种子数据）
make dev-api

# 终端 3：启动访客端 H5 + Widget (:5173)
make dev-visitor

# 终端 4：启动坐席端工作台 (:5174)
make dev-desk
```

也可随时手动写入演示数据包（仅对尚无会话的工作区生效）：

```bash
make seed-demo
```

### 可选：使用 `vera adk` 通用 CLI 调试智能体

Vera 2.0 在同一二进制中内置了 ADK-Go v2 通用启动器（`console` + `web`），无需启动前端即可直接与 PostgreSQL 持久化的智能体交互或开启 ADK Web 调试面板：

```bash
# 交互式终端对话
GOTOOLCHAIN=auto go run ./cmd/vera adk console

# 启动内置 ADK Web 调试服务（含 webui、a2a、appinfo、api）
GOTOOLCHAIN=auto go run ./cmd/vera adk web api webui a2a appinfo
```

## 第四步：访问入口

- **坐席工作台**：`http://127.0.0.1:5174/desk`
  - 默认演示账号：`admin@vera.local` / `vera-admin-123`
  - 顶栏支持一键切换 **极简浅色（Light）与纯黑深色（True-Black Dark）** 及 **中/英双语**。
  - 导航栏进入 **`/desk/runtime`** 可实时查看 ADK 运行时模型目录、A2A/ADK 发现端点与全渠道出站队列。
  - 或在登录页直接点击 **「一键创建独立体验空间」**，即时分配独立隔离 Workspace 并自动打开 4 步交互式新手向导。
- **访客端 H5**：`http://127.0.0.1:5173/`
- **健康检查与 A2A 发现卡**：`http://127.0.0.1:8088/healthz` · `http://127.0.0.1:8088/.well-known/agent-card.json`
