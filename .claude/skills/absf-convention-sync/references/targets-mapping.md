# Targets → Glob 映射速查表

完整的 `targets` 到 glob 路径映射表。项目级技能 `absf-convention-sync`（名称裸写，不加插件前缀）用它作为第一层基础映射，后续结合正文语义（第二层）和项目实际结构（第三层）进一步收窄。

> **三层递进原则**：本表是第一层（粗分类兜底）。第二层根据 convention 正文关键词调整 glob（如正文提到 MyBatis-Plus 则排除 Repository 模式），第三层扫描项目目录结构收窄到实际路径。详见 SKILL.md 中的「三层递进式路径生成」。

## Java / Spring Boot

### 架构分层

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| controller | `**/*Controller.java` | `**/*Controller.java` | Controller 代码审查规则 |
| service | `**/*Service.java`, `**/*ServiceImpl.java` | `**/*Service.java` | Service 代码审查规则 |
| manager | `**/*Manager.java` | `**/*Manager.java` | Manager 层代码审查规则 |
| handler | `**/*Handler.java` | `**/*Handler.java` | Handler 代码审查规则 |
| mapper | `**/*Mapper.java` | `**/*Mapper.java` | Mapper 代码审查规则 |
| repository | `**/*Repository.java` | `**/*Mapper.java` | （并入 mapper 规则） |
| dao | `**/*DAO.java` | `**/*Mapper.java` | （并入 mapper 规则） |

### 数据对象

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| dto | `**/*DTO.java` | `**/*DTO.java` | DTO 代码审查规则 |
| vo | `**/*VO.java` | `**/*VO.java` | VO 代码审查规则 |
| bo | `**/*BO.java` | `**/*BO.java` | BO 代码审查规则 |
| req / request | `**/*Req.java`, `**/*Request.java` | `**/*Req.java` | 请求对象代码审查规则 |
| resp / response | `**/*Resp.java`, `**/*Response.java` | `**/*Resp.java` | 响应对象代码审查规则 |
| entity | `**/*Entity.java` | `**/*Entity.java` | Entity 代码审查规则 |
| do | `**/*DO.java` | `**/*DO.java` | DO 代码审查规则 |
| domain-object | `**/domain/**/*.java` | `**/domain/**/*.java` | 领域对象代码审查规则 |

### 公共组件

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| config / properties | `**/*Config*.java`, `**/*Properties.java` | `**/*Config*.java` | 配置类代码审查规则 |
| autoconfiguration | `**/*AutoConfiguration.java` | `**/*AutoConfiguration.java` | 自动配置类审查规则 |
| exception | `**/*Exception.java`, `**/*Error.java` | `**/*Exception.java` | 异常类代码审查规则 |
| enums / enum | `**/*Enum.java`, `**/*Enums.java` | `**/*Enum.java` | 枚举类代码审查规则 |
| constant / constants | `**/*Constant*.java`, `**/*Constants.java` | `**/*Constant*.java` | 常量类代码审查规则 |
| util / utils | `**/*Util*.java`, `**/*Utils.java` | `**/*Util*.java` | 工具类代码审查规则 |
| interceptor | `**/*Interceptor.java` | `**/*Interceptor.java` | 拦截器代码审查规则 |
| filter | `**/*Filter.java` | `**/*Filter.java` | 过滤器代码审查规则 |
| listener | `**/*Listener.java` | `**/*Listener.java` | 监听器代码审查规则 |
| advice | `**/*Advice.java` | `**/*Advice.java` | Advice 代码审查规则 |
| converter | `**/*Converter.java`, `**/*Convert.java` | `**/*Converter.java` | 转换器代码审查规则 |
| assembler | `**/*Assembler.java` | `**/*Assembler.java` | 组装器代码审查规则 |
| factory | `**/*Factory.java` | `**/*Factory.java` | 工厂类代码审查规则 |
| strategy | `**/*Strategy.java` | `**/*Strategy.java` | 策略类代码审查规则 |

### 测试 & 构建 & 通用

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| transaction | `**/*Service.java` | `**/*Service.java` | （并入 Service 规则） |
| test | `**/*Test.java`, `**/test/**` | `**/src/test/java/**/*.java` | 测试代码审查规则 |
| java | `**/*.java` | `**/*.java` | Java 通用代码审查规则 |
| pom / module / build | `**/pom.xml` | `**/pom.xml` | Maven POM 审查规则 |
| xml / mapper-xml | — | `**/*mapper*.xml` | MyBatis XML 映射文件审查规则 |
| docs | — | `**/docs-wiki/**/*.md` | 文档审查规则 |
| yml / yaml / properties-config | `**/*.yml`, `**/*.yaml`, `**/*.properties` | `**/*.yml` | 配置文件审查规则 |

## 前端 / Vue

### 视图 & 组件

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| vue / component | `**/*.vue` | `**/*.vue` | Vue 组件代码审查规则 |
| view / page | `**/views/**/*.vue`, `**/pages/**/*.vue` | `**/views/**/*.vue` | 页面/视图代码审查规则 |
| layout | `**/layouts/**/*.vue`, `**/layout/**/*.vue` | `**/layouts/**/*.vue` | 布局组件代码审查规则 |

### 逻辑层

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| ts / typescript | `**/*.ts` | `**/*.ts` | TypeScript 通用代码审查规则 |
| store | `**/stores/**/*.ts` | `**/stores/**/*.ts` | 状态管理代码审查规则 |
| composable | `**/composables/**/*.ts` | `**/composables/**/*.ts` | Composable 代码审查规则 |
| api / service | `**/api/**/*.ts` | `**/api/**/*.ts` | API 层代码审查规则 |
| router | `**/router/**/*.ts` | `**/router/**/*.ts` | 路由代码审查规则 |
| dto | `**/api/**/*.ts` | `**/api/**/*.ts` | （并入 API 层规则） |
| types / type | `**/types/**/*.ts`, `**/*.d.ts` | `**/types/**/*.ts` | 类型定义代码审查规则 |
| util / utils | `**/utils/**/*.ts`, `**/*Util*.ts` | `**/utils/**/*.ts` | 工具函数代码审查规则 |
| hook / hooks | `**/hooks/**/*.ts` | `**/hooks/**/*.ts` | Hooks 代码审查规则 |
| directive | `**/directives/**/*.ts` | `**/directives/**/*.ts` | 指令代码审查规则 |

### 样式 & 资源

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| style | `**/*.css`, `**/*.scss`, `**/*.less` | `**/*.{css,scss,less}` | 样式文件审查规则 |

### 测试 & 构建 & 通用

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| test | `**/*.{test,spec}.{ts,js,vue}`, `**/test/**`, `**/__tests__/**` | `**/*.{test,spec}.{ts,js,vue}` | 前端测试代码审查规则 |
| package.json | `**/package.json` | `**/package.json` | 前端 package.json 审查规则 |
| docs | — | `**/docs-wiki/**/*.md` | 文档审查规则 |
| config | `**/vite.config.*`, `**/vue.config.*`, `**/tsconfig*.json` | `**/vite.config.*` | 前端配置审查规则 |

## 通用：约定与文档文件

| 对象类型 | Claude rules path | OCR rule path | 规则名称 |
|----------|------------------|---------------|----------|
| convention | `docs/agent-resources/conventions/**/*.md` | `docs/agent-resources/conventions/**/*.md` | 约定文件审查规则 |
| markdown | `**/*.md` | `**/*.md` | Markdown 文件审查规则 |

## 说明

- **第一层（基础兜底）**：本表定义的默认映射，作为路径生成的起点
- **第二层（语义调整）**：根据 convention 正文关键词调整 glob，如正文提到 MyBatis-Plus 时将 repository 并入 mapper、排除 DAO 模式
- **第三层（结构收窄）**：扫描目标项目实际目录，把 glob 收窄到项目存在的路径；识别失败则 fallback 到上一层结果
- **同一 target 在两类产物中的 glob 可能不同**：Claude rules 倾向更宽泛（多路径命中），OCR 倾向更精确（减少无效 review）
- **"并入"表示不单独生成规则**：内容合并到对应主规则中，避免重复
- **上表未覆盖的类型**：按命名惯例推导合理的 path，并在生成报告中标注"新增类型"
