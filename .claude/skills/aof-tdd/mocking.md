# 何时使用 mock

只在**系统边界**使用 mock：

- 外部 API（支付、短信、邮件、第三方服务）；
- 数据库（有时——优先用真实测试库）；
- 时间与随机数；
- 文件系统（有时）。

不要 mock：

- 自己的类与模块；
- 内部协作者；
- 任何你自己可控的东西。

mock 自有类会把测试绑到内部结构：一旦拆分或重命名内部类，行为没变测试却红。这类替换改用真实实现或测试替身（内存实现），接缝仍是公开接口。

## 可 mock 化的设计

系统边界上的接口要设计成易于替换实现：

### 1. 构造注入

外部依赖从外部传入，不在内部创建。

```java
// 易 mock：依赖由外部注入
public class PaymentProcessor {
    private final PaymentClient client;

    public PaymentProcessor(PaymentClient client) {
        this.client = client;
    }

    public Receipt process(Order order) {
        return client.charge(order.total());
    }
}

// 难 mock：依赖在内部创建
public class PaymentProcessor {
    public Receipt process(Order order) {
        PaymentClient client = new StripeClient(System.getenv("STRIPE_KEY"));
        return client.charge(order.total());
    }
}
```

依赖内部创建时，测试只能用静态 mock 工具或环境变量绕开，测试与实现细节绑死。

### 2. 按操作拆分的 SDK 式接口

为每个外部操作建一个明确方法，不用一个带条件分支的通用调用器。

```java
// 好：每个方法可独立替换，返回结构单一
public interface OrderApi {
    User getUser(String id);
    List<Order> getOrders(String userId);
    Order createOrder(OrderDraft draft);
}

// 坏：替换要实现必须按路径判断，测试准备里塞条件逻辑
public interface GenericApi {
    Response fetch(String path, Map<String, String> params);
}
```

SDK 式接口带来的好处：

- 每个测试替身只返回一种确定的形状；
- 测试准备阶段没有条件逻辑；
- 一眼看出测试覆盖了哪些外部操作；
- 每个操作有独立类型，编译期可校验。

改编自 mattpocock/skills 的 tdd 技能（MIT License, Copyright (c) 2026 Matt Pocock）：https://github.com/mattpocock/skills
