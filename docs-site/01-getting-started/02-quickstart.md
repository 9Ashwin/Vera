# 5 分钟本地部署与体验

## 前置条件

- **Go** `>= 1.25`
- **Node.js** `>= 22` + **pnpm** `>= 10`
- **Docker**（用于启动 PostgreSQL 17 ParadeDB/pgvector 与 Redis 7）

## 第一步：启动基础设施

```bash
git clone https://github.com/9Ashwin/vera.git
cd vera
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
# 1. 对话模型（任意 OpenAI 兼容接口）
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

# 终端 2：启动 Vera Go API（自动执行数据库迁移 + 种子数据）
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

## 第四步：访问入口

- **坐席工作台**：`http://127.0.0.1:5174/desk`
  - 默认演示账号：`admin@vera.local` / `vera-admin-123`
  - 或在登录页直接点击 **「一键创建独立体验空间」**，即时分配独立隔离 Workspace 并自动打开 4 步交互式新手向导。
- **访客端 H5**：`http://127.0.0.1:5173/`
- **健康检查**：`http://127.0.0.1:8088/healthz`
