# 好测试与坏测试对照

## 好测试

**集成风格**：走真实接口，不 mock 内部部件。

```java
@Test
void 用户可用有效购物车下单() {
    Cart cart = Cart.create();
    cart.add(Product.of("sku-1", new BigDecimal("10.00")));

    CheckoutResult result = checkoutService.checkout(cart, PaymentMethod.of("alipay"));

    assertThat(result.status()).isEqualTo(CheckoutStatus.CONFIRMED);
}
```

特征：

- 验证调用方关心的行为；
- 只用公开 API；
- 内部重构不导致测试失败；
- 描述做什么（WHAT），不描述怎么做（HOW）；
- 一个逻辑断言；
- 期望值是独立字面值。

## 坏测试

### 实现耦合

与内部结构绑定的测试。

```java
// 坏：验证内部协作者被调用
@Test
void 下单时调用支付服务() {
    PaymentService payment = mock(PaymentService.class);
    when(payment.charge(any())).thenReturn(Receipt.ok());

    checkoutService.checkout(cart, payment);

    verify(payment).charge(new BigDecimal("10.00"));
}
```

危险信号：

- mock 内部协作者；
- 测试私有方法；
- 断言调用次数或顺序；
- 行为没变、重构后测试红；
- 测试名描述 HOW 而非 WHAT。

### 旁路验证

不通过接口取结果，而是绕过接口查底层存储。

```java
// 坏：绕过接口查数据库
@Test
void 创建用户写入数据库() {
    userService.create("Alice");

    Map<String, Object> row = jdbcTemplate.queryForMap(
            "SELECT * FROM users WHERE name = ?", "Alice");
    assertThat(row).isNotEmpty();
}

// 好：通过接口验证
@Test
void 创建的用户可被检索到() {
    User created = userService.create("Alice");

    User retrieved = userService.get(created.id());

    assertThat(retrieved.name()).isEqualTo("Alice");
}
```

### 同义反复

期望值用与实现相同的方式重算，测试按构造必然通过。

```java
// 坏：期望值照实现的算法重算
@Test
void 合计金额等于各项之和() {
    List<Item> items = List.of(item("10.00"), item("5.00"));
    BigDecimal expected = items.stream()
            .map(Item::price)
            .reduce(BigDecimal.ZERO, BigDecimal::add);

    assertThat(orderService.total(items)).isEqualByComparingTo(expected);
}

// 好：期望值是独立字面值
@Test
void 合计金额等于各项之和() {
    List<Item> items = List.of(item("10.00"), item("5.00"));

    assertThat(orderService.total(items)).isEqualByComparingTo(new BigDecimal("15.00"));
}
```

### 横向切片

一次写完全部测试再写实现。

```java
// 坏：先批量写四个测试，再回头写实现
@Test void 空购物车下单被拒() { ... }
@Test void 单一商品下单成功() { ... }
@Test void 多商品下单成功() { ... }
@Test void 库存不足下单失败() { ... }
// 四条写完后才开始写 checkoutService
```

改为垂直切片：写「空购物车下单被拒」→ 让它绿 → 写「单一商品下单成功」→ 让它绿 → 逐条推进，每轮依据上一轮学到的实现细节调整下一条测试的接缝与断言。

改编自 mattpocock/skills 的 tdd 技能（MIT License, Copyright (c) 2026 Matt Pocock）：https://github.com/mattpocock/skills
