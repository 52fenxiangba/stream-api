package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/mozillazg/go-pinyin"
	"maps"
	"math"
	"math/rand/v2"
	"mime"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var mdCellReplacer = strings.NewReplacer("\\", "\\\\", "|", "\\|", "\r\n", "<br>", "\n", "<br>", "\r", "<br>")

var dataTools = []API{
	{ID: "voltage", Name: "电压换算", Group: "单位换算", Icon: "电", Sample: "1,V", Desc: "输入数值和单位，返回电压在各单位下的换算结果。", Field: "数值,单位（区分大小写）· V、mV、kV、uV"},
	{ID: "current", Name: "电流换算", Group: "单位换算", Icon: "电", Sample: "1,A", Desc: "输入数值和单位，返回电流在各单位下的换算结果。", Field: "数值,单位（区分大小写）· A、mA、kA、uA"},
	{ID: "resistance", Name: "电阻换算", Group: "单位换算", Icon: "电", Sample: "1,ohm", Desc: "输入数值和单位，返回电阻在各单位下的换算结果。", Field: "数值,单位（区分大小写）· ohm、kohm、Mohm、mohm"},
	{ID: "capacity", Name: "电容量换算", Group: "单位换算", Icon: "电", Sample: "1,F", Desc: "输入数值和单位，返回电容量在各单位下的换算结果。", Field: "数值,单位（区分大小写）· F、mF、uF、nF、pF"},
	{ID: "inductance", Name: "电感换算", Group: "单位换算", Icon: "电", Sample: "1,H", Desc: "输入数值和单位，返回电感在各单位下的换算结果。", Field: "数值,单位（区分大小写）· H、mH、uH、nH"},
	{ID: "charge", Name: "电荷量换算", Group: "单位换算", Icon: "电", Sample: "1,C", Desc: "输入数值和单位，返回电荷量在各单位下的换算结果。", Field: "数值,单位（区分大小写）· C、mC、Ah、mAh"},
	{ID: "conductance", Name: "电导换算", Group: "单位换算", Icon: "电", Sample: "1,S", Desc: "输入数值和单位，返回电导在各单位下的换算结果。", Field: "数值,单位（区分大小写）· S、mS、uS、nS"},
	{ID: "flux", Name: "磁通量换算", Group: "单位换算", Icon: "磁", Sample: "1,Wb", Desc: "输入数值和单位，返回磁通量在各单位下的换算结果。", Field: "数值,单位（区分大小写）· Wb、mWb、uWb、Mx"},
	{ID: "tesla", Name: "磁感应强度换算", Group: "单位换算", Icon: "磁", Sample: "1,T", Desc: "输入数值和单位，返回磁感应强度在各单位下的换算结果。", Field: "数值,单位（区分大小写）· T、mT、uT、G"},
	{ID: "lux", Name: "照度换算", Group: "单位换算", Icon: "照", Sample: "1,lx", Desc: "输入数值和单位，返回照度在各单位下的换算结果。", Field: "数值,单位（区分大小写）· lx、klx、fc、ph"},
	{ID: "acceleration", Name: "加速度换算", Group: "单位换算", Icon: "加", Sample: "1,m/s2", Desc: "输入数值和单位，返回加速度在各单位下的换算结果。", Field: "数值,单位（区分大小写）· m/s2、Gal、g、ft/s2"},
	{ID: "torque", Name: "扭矩换算", Group: "单位换算", Icon: "扭", Sample: "1,Nm", Desc: "输入数值和单位，返回扭矩在各单位下的换算结果。", Field: "数值,单位（区分大小写）· Nm、Ncm、kNm、lbf.ft"},
	{ID: "flowrate", Name: "体积流量换算", Group: "单位换算", Icon: "体", Sample: "1,L/s", Desc: "输入数值和单位，返回体积流量在各单位下的换算结果。", Field: "数值,单位（区分大小写）· L/s、L/min、m3/s、m3/h"},
	{ID: "massflow", Name: "质量流量换算", Group: "单位换算", Icon: "质", Sample: "1,kg/s", Desc: "输入数值和单位，返回质量流量在各单位下的换算结果。", Field: "数值,单位（区分大小写）· kg/s、g/s、kg/h、t/h"},
	{ID: "viscosity", Name: "动力黏度换算", Group: "单位换算", Icon: "动", Sample: "1,Pa.s", Desc: "输入数值和单位，返回动力黏度在各单位下的换算结果。", Field: "数值,单位（区分大小写）· Pa.s、mPa.s、P、cP"},
	{ID: "kinematic", Name: "运动黏度换算", Group: "单位换算", Icon: "运", Sample: "1,m2/s", Desc: "输入数值和单位，返回运动黏度在各单位下的换算结果。", Field: "数值,单位（区分大小写）· m2/s、mm2/s、St、cSt"},
	{ID: "rainfall", Name: "降雨强度换算", Group: "单位换算", Icon: "降", Sample: "1,mm/h", Desc: "输入数值和单位，返回降雨强度在各单位下的换算结果。", Field: "数值,单位（区分大小写）· mm/h、mm/min、in/h、mm/d"},
	{ID: "resolution", Name: "打印分辨率换算", Group: "单位换算", Icon: "打", Sample: "1,dpi", Desc: "输入数值和单位，返回打印分辨率在各单位下的换算结果。", Field: "数值,单位（区分大小写）· dpi、dpcm、dpmm"},
	{ID: "solidangle", Name: "立体角换算", Group: "单位换算", Icon: "立", Sample: "1,sr", Desc: "输入数值和单位，返回立体角在各单位下的换算结果。", Field: "数值,单位（区分大小写）· sr、deg2、sphere"},
	{ID: "rotation", Name: "角速度换算", Group: "单位换算", Icon: "角", Sample: "1,rad/s", Desc: "输入数值和单位，返回角速度在各单位下的换算结果。", Field: "数值,单位（区分大小写）· rad/s、deg/s、rpm、turn/s"},
	{ID: "sortlength", Name: "按长度排序", Group: "文本整理", Icon: "按", Sample: "溪流 API\n中文\n\n中文", Desc: "按字符数从短到长稳定排序各行。", Field: "按字符数从短到长稳定排序各行"},
	{ID: "revlines", Name: "倒序行", Group: "文本整理", Icon: "倒", Sample: "溪流 API\n中文\n\n中文", Desc: "反转行的先后顺序并保留行内文字。", Field: "反转行的先后顺序并保留行内文字"},
	{ID: "trimlines", Name: "行首尾清理", Group: "文本整理", Icon: "行", Sample: "溪流 API\n中文\n\n中文", Desc: "清理每行首尾的空白字符。", Field: "清理每行首尾的空白字符"},
	{ID: "blankcount", Name: "空行统计", Group: "文本整理", Icon: "空", Sample: "溪流 API\n中文\n\n中文", Desc: "返回仅包含空白字符或为空的行号。", Field: "返回仅包含空白字符或为空的行号"},
	{ID: "longest", Name: "最长行", Group: "文本整理", Icon: "最", Sample: "溪流 API\n中文\n\n中文", Desc: "提取字符数最多的所有行。", Field: "提取字符数最多的所有行"},
	{ID: "singleton", Name: "唯一出现行", Group: "文本整理", Icon: "唯", Sample: "溪流 API\n中文\n\n中文", Desc: "提取仅出现一次的行并保留原顺序。", Field: "提取仅出现一次的行并保留原顺序"},
	{ID: "linecounts", Name: "行频次表", Group: "文本整理", Icon: "行", Sample: "溪流 API\n中文\n\n中文", Desc: "统计完全相同行的出现次数。", Field: "统计完全相同行的出现次数"},
	{ID: "lineescape", Name: "JSON行转义", Group: "文本整理", Icon: "J", Sample: "溪流 API\n中文\n\n中文", Desc: "将各行分别转换为带双引号的JSON字符串。", Field: "将各行分别转换为带双引号的JSON字符串"},
	{ID: "bullet", Name: "无序列表", Group: "文本整理", Icon: "无", Sample: "溪流 API\n中文\n\n中文", Desc: "把每个非空行转换为Markdown无序列表项。", Field: "把每个非空行转换为Markdown无序列表项"},
	{ID: "checklist", Name: "任务清单", Group: "文本整理", Icon: "任", Sample: "溪流 API\n中文\n\n中文", Desc: "将非空行转换为未勾选的Markdown任务。", Field: "将非空行转换为未勾选的Markdown任务"},
	{ID: "linehash", Name: "逐行摘要", Group: "文本整理", Icon: "逐", Sample: "溪流 API\n中文\n\n中文", Desc: "逐行计算SHA256十六进制摘要。", Field: "逐行计算SHA256十六进制摘要"},
	{ID: "linewords", Name: "行词数", Group: "文本整理", Icon: "行", Sample: "溪流 API\n中文\n\n中文", Desc: "逐行统计以空白分隔的词数。", Field: "逐行统计以空白分隔的词数"},
	{ID: "jsonvalues", Name: "对象值列表", Group: "开发工具", Icon: "对", Sample: "{\"App\":\"溪流\",\"count\":2,\"memo\":null}", Desc: "按键名升序提取顶层对象的值。", Field: "按键名升序提取顶层对象的值"},
	{ID: "jsonpairs", Name: "对象键值对", Group: "开发工具", Icon: "对", Sample: "{\"App\":\"溪流\",\"count\":2,\"memo\":null}", Desc: "将对象转为按键名排序的二元数组列表。", Field: "将对象转为按键名排序的二元数组列表"},
	{ID: "jsoninvert", Name: "反转键值", Group: "开发工具", Icon: "反", Sample: "{\"a\":\"x\",\"b\":\"x\"}", Desc: "将字符串值分组映射到对应的键名列表。", Field: "将字符串值分组映射到对应的键名列表"},
	{ID: "jsonomit", Name: "去空字段", Group: "开发工具", Icon: "去", Sample: "{\"App\":\"溪流\",\"count\":2,\"memo\":null}", Desc: "去掉对象顶层的空字符串与空值字段。", Field: "去掉对象顶层的空字符串与空值字段"},
	{ID: "jsonrename", Name: "键名小写", Group: "开发工具", Icon: "键", Sample: "{\"App\":\"溪流\",\"count\":2,\"memo\":null}", Desc: "将顶层键名统一为小写并拒绝键名冲突。", Field: "将顶层键名统一为小写并拒绝键名冲突"},
	{ID: "jsonselect", Name: "字符串字段", Group: "开发工具", Icon: "字", Sample: "{\"App\":\"溪流\",\"count\":2,\"memo\":null}", Desc: "提取对象顶层所有字符串类型的字段。", Field: "提取对象顶层所有字符串类型的字段"},
	{ID: "jsonquery", Name: "查询串解析表", Group: "开发工具", Icon: "查", Sample: "a=1&a=2&b=3", Desc: "将查询字符串转换为保留重复参数的键值数组表。", Field: "将查询字符串转换为保留重复参数的键值数组表"},
	{ID: "jsonkinds", Name: "字段类型表", Group: "开发工具", Icon: "字", Sample: "{\"App\":\"溪流\",\"count\":2,\"memo\":null}", Desc: "返回顶层各字段对应的JSON类型名称。", Field: "返回顶层各字段对应的JSON类型名称"},
	{ID: "abssum", Name: "绝对值之和", Group: "数值分析", Icon: "绝", Sample: "1,-2,3,0,4", Desc: "求序列各项绝对值的总和。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "cumavg", Name: "累积均值", Group: "数值分析", Icon: "累", Sample: "1,-2,3,0,4", Desc: "返回截至每个位置的算术平均值。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "posneg", Name: "正负值分布", Group: "数值分析", Icon: "正", Sample: "1,-2,3,0,4", Desc: "分别统计正数、负数和零的数量。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "maxsub", Name: "最大连续和", Group: "数值分析", Icon: "最", Sample: "1,-2,3,0,4", Desc: "计算非空连续子数组的最大和。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "peaks", Name: "局部峰值", Group: "数值分析", Icon: "局", Sample: "1,-2,3,0,4", Desc: "返回严格大于左右相邻值的位置，从一开始。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "valleys", Name: "局部谷值", Group: "数值分析", Icon: "局", Sample: "1,-2,3,0,4", Desc: "返回严格小于左右相邻值的位置，从一开始。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "softmax", Name: "概率归一化", Group: "数值分析", Icon: "概", Sample: "1,-2,3,0,4", Desc: "使用稳定的指数归一化算法返回概率向量。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "unitvector", Name: "单位向量", Group: "数值分析", Icon: "单", Sample: "1,-2,3,0,4", Desc: "将非零向量除以其欧氏范数。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "autodiff", Name: "二阶差分", Group: "数值分析", Icon: "二", Sample: "1,-2,3,0,4", Desc: "计算等间距序列二阶差分，至少三项。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "ranksum", Name: "顺序逆序对", Group: "数值分析", Icon: "顺", Sample: "1,-2,3,0,4", Desc: "统计左侧值严格大于右侧值的数对数量。", Field: "逗号分隔的数值，绝对值不超过一百万"},
	{ID: "lengthunit", Name: "长度换算", Group: "单位换算", Icon: "长", Sample: "1,m", Desc: "长度换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· m、km、cm、mm、ft、in、mi"},
	{ID: "areaunit", Name: "面积换算", Group: "单位换算", Icon: "面", Sample: "1,m2", Desc: "面积换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· m2、km2、ha、acre、ft2"},
	{ID: "volumeunit", Name: "容积换算", Group: "单位换算", Icon: "容", Sample: "1,L", Desc: "容积换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· L、mL、m3、usgal"},
	{ID: "massunit", Name: "质量换算", Group: "单位换算", Icon: "质", Sample: "1,kg", Desc: "质量换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· kg、g、mg、t、lb、oz"},
	{ID: "speedunit", Name: "速度换算", Group: "单位换算", Icon: "速", Sample: "1,m/s", Desc: "速度换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· m/s、km/h、mph、knot"},
	{ID: "pressureunit", Name: "压强换算", Group: "单位换算", Icon: "压", Sample: "1,Pa", Desc: "压强换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· Pa、kPa、bar、atm、psi"},
	{ID: "energyunit", Name: "能量换算", Group: "单位换算", Icon: "能", Sample: "1,J", Desc: "能量换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· J、kJ、Wh、kWh、kcal"},
	{ID: "powerunit", Name: "功率换算", Group: "单位换算", Icon: "功", Sample: "1,W", Desc: "功率换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· W、kW、MW、mW"},
	{ID: "angleunit", Name: "角度换算", Group: "单位换算", Icon: "角", Sample: "1,deg", Desc: "角度换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· deg、rad、turn、grad"},
	{ID: "storageunit", Name: "存储容量", Group: "单位换算", Icon: "存", Sample: "1,B", Desc: "存储容量，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· B、bit、KB、MB、GB、KiB、MiB、GiB"},
	{ID: "bitrate", Name: "传输速率", Group: "单位换算", Icon: "传", Sample: "1,Mbps", Desc: "传输速率，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· Mbps、bps、Kbps、Gbps、MB/s、MiB/s"},
	{ID: "frequency", Name: "频率换算", Group: "单位换算", Icon: "频", Sample: "1,Hz", Desc: "频率换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· Hz、kHz、MHz、GHz、rpm"},
	{ID: "timeunit", Name: "时间单位", Group: "单位换算", Icon: "时", Sample: "1,s", Desc: "时间单位，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· s、ms、min、h、d、week"},
	{ID: "density", Name: "密度换算", Group: "单位换算", Icon: "密", Sample: "1,kg/m3", Desc: "密度换算，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· kg/m3、g/cm3、g/L、lb/ft3"},
	{ID: "forceunit", Name: "力的单位", Group: "单位换算", Icon: "力", Sample: "1,N", Desc: "力的单位，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· N、kN、mN、dyn、kgf"},
	{ID: "typography", Name: "印刷尺寸", Group: "单位换算", Icon: "印", Sample: "1,px", Desc: "印刷尺寸，输入数值及单位，返回所有支持单位的换算结果。", Field: "数值,单位（区分大小写）· px、pt、in、mm、cm"},
	{ID: "circle", Name: "圆形计算", Group: "数学计算", Icon: "圆", Sample: "3", Desc: "输入半径，返回周长和面积。", Field: "输入半径，返回周长和面积"},
	{ID: "triangle", Name: "三角形面积", Group: "数学计算", Icon: "三", Sample: "3,4,5", Desc: "输入三边，按海伦公式计算面积。", Field: "输入三边，按海伦公式计算面积"},
	{ID: "quadratic", Name: "二次方程", Group: "数学计算", Icon: "二", Sample: "1,-3,2", Desc: "输入二次、一次和常数系数，返回实数根。", Field: "输入二次、一次和常数系数，返回实数根"},
	{ID: "percent", Name: "百分比变化", Group: "数学计算", Icon: "百", Sample: "80,120", Desc: "输入原值与新值，返回相对变化百分数。", Field: "输入原值与新值，返回相对变化百分数"},
	{ID: "weighted", Name: "加权平均", Group: "数学计算", Icon: "加", Sample: "[[80,1],[95,2]]", Desc: "每行填数值和非负权重。", Field: "每行填数值和非负权重"},
	{ID: "cumsum", Name: "累计求和", Group: "数学计算", Icon: "累", Sample: "1,2,3,4", Desc: "输入逗号分隔的数列，返回各前缀和。", Field: "输入逗号分隔的数列，返回各前缀和"},
	{ID: "delta", Name: "相邻差分", Group: "数学计算", Icon: "相", Sample: "1,4,9,16", Desc: "输入数列，依次用后一项减去前一项。", Field: "输入数列，依次用后一项减去前一项"},
	{ID: "moving", Name: "滑动平均", Group: "数学计算", Icon: "滑", Sample: "3,2,4,6,8", Desc: "第一项为窗口大小，其后为逗号分隔的数列。", Field: "第一项为窗口大小，其后为逗号分隔的数列"},
	{ID: "roman", Name: "罗马数字", Group: "数学计算", Icon: "罗", Sample: "1994", Desc: "将1至3999的整数转换为罗马数字。", Field: "将1至3999的整数转换为罗马数字"},
	{ID: "factors", Name: "质因数分解", Group: "数学计算", Icon: "质", Sample: "360", Desc: "分解2至4294967295的整数并保留重复因子。", Field: "分解2至4294967295的整数并保留重复因子"},
	{ID: "jsonpath", Name: "JSON路径取值", Group: "开发工具", Icon: "J", Sample: "city.name,{\"city\":{\"name\":\"上海\"}}", Desc: "输入点分隔对象路径和JSON对象。", Field: "输入点分隔对象路径和JSON对象"},
	{ID: "jsonflat", Name: "JSON对象展开", Group: "开发工具", Icon: "J", Sample: "{\"a\":{\"b\":2}}", Desc: "将嵌套对象展开为JSON指针路径键值对。", Field: "将嵌套对象展开为JSON指针路径键值对"},
	{ID: "jsoncsv", Name: "记录转CSV", Group: "开发工具", Icon: "记", Sample: "[{\"城市\":\"上海\",\"数量\":3}]", Desc: "输入同字段JSON对象数组，按字段名排序导出CSV文本。", Field: "输入同字段JSON对象数组，按字段名排序导出CSV文本"},
	{ID: "csvjson", Name: "CSV转记录", Group: "开发工具", Icon: "C", Sample: "id,city\n1,上海", Desc: "将含唯一列名的CSV转换为字符串对象数组。", Field: "将含唯一列名的CSV转换为字符串对象数组"},
	{ID: "ndjson", Name: "数组转JSON行", Group: "开发工具", Icon: "数", Sample: "[{\"id\":1},{\"id\":2}]", Desc: "将JSON数组转换为每行一个值的文本。", Field: "将JSON数组转换为每行一个值的文本"},
	{ID: "listchunk", Name: "数组分块", Group: "开发工具", Icon: "数", Sample: "2,[1,2,3,4,5]", Desc: "输入块大小和JSON数组。", Field: "输入块大小和JSON数组"},
	{ID: "markdown", Name: "Markdown表格", Group: "开发工具", Icon: "M", Sample: "名称,版本\nGo,1.27", Desc: "输入带表头的CSV并生成表格源码。", Field: "输入带表头的CSV并生成表格源码"},
	{ID: "mimeparts", Name: "媒体类型解析", Group: "开发工具", Icon: "媒", Sample: "text/html;charset=utf-8", Desc: "拆分MIME类型和参数。", Field: "拆分MIME类型和参数"},
	{ID: "maildate", Name: "邮件日期解析", Group: "开发工具", Icon: "邮", Sample: "Mon, 02 Jan 2006 15:04:05 -0700", Desc: "将带时区的邮件日期转为UTC。", Field: "将带时区的邮件日期转为UTC"},
	{ID: "slugcn", Name: "拼音短链接", Group: "文本整理", Icon: "拼", Sample: "中国杭州", Desc: "将汉字转为小写拼音并用连字符分隔。", Field: "将汉字转为小写拼音并用连字符分隔"},
	{ID: "hanratio", Name: "汉字占比", Group: "文本整理", Icon: "汉", Sample: "Go语言", Desc: "计算汉字占所有非空白码点的百分比。", Field: "计算汉字占所有非空白码点的百分比"},
	{ID: "intersect", Name: "行交集", Group: "文本整理", Icon: "行", Sample: "春\n夏\n---\n夏\n秋", Desc: "使用独立的三连字符行分隔两组文本，返回共有行。", Field: "使用独立的三连字符行分隔两组文本，返回共有行"},
	{ID: "shuffle", Name: "随机打乱", Group: "文本整理", Icon: "随", Sample: "春\n夏\n秋", Desc: "将多行文本按随机顺序返回。", Field: "将多行文本按随机顺序返回"},
	{ID: "linefilter", Name: "关键词筛行", Group: "文本整理", Icon: "关", Sample: "蓝,蓝天\n白云", Desc: "输入关键词和多行文本，返回包含关键词的行。", Field: "输入关键词和多行文本，返回包含关键词的行"},
}
var units = map[string]map[string]float64{
	"voltage":      {"V": 1, "mV": 0.001, "kV": 1000, "uV": 0.000001},
	"current":      {"A": 1, "mA": 0.001, "kA": 1000, "uA": 0.000001},
	"resistance":   {"ohm": 1, "kohm": 1000, "Mohm": 1000000, "mohm": 0.001},
	"capacity":     {"F": 1, "mF": 0.001, "uF": 0.000001, "nF": 1e-9, "pF": 1e-12},
	"inductance":   {"H": 1, "mH": 0.001, "uH": 0.000001, "nH": 1e-9},
	"charge":       {"C": 1, "mC": 0.001, "Ah": 3600, "mAh": 3.6},
	"conductance":  {"S": 1, "mS": 0.001, "uS": 0.000001, "nS": 1e-9},
	"flux":         {"Wb": 1, "mWb": 0.001, "uWb": 0.000001, "Mx": 1e-8},
	"tesla":        {"T": 1, "mT": 0.001, "uT": 0.000001, "G": 0.0001},
	"lux":          {"lx": 1, "klx": 1000, "fc": 10.76391041671, "ph": 10000},
	"acceleration": {"m/s2": 1, "Gal": 0.01, "g": 9.80665, "ft/s2": 0.3048},
	"torque":       {"Nm": 1, "Ncm": 0.01, "kNm": 1000, "lbf.ft": 1.3558179483314},
	"flowrate":     {"L/s": 1, "L/min": 0.016666666666666666, "m3/s": 1000, "m3/h": 0.2777777777777778},
	"massflow":     {"kg/s": 1, "g/s": 0.001, "kg/h": 0.0002777777777777778, "t/h": 0.2777777777777778},
	"viscosity":    {"Pa.s": 1, "mPa.s": 0.001, "P": 0.1, "cP": 0.001},
	"kinematic":    {"m2/s": 1, "mm2/s": 0.000001, "St": 0.0001, "cSt": 0.000001},
	"rainfall":     {"mm/h": 1, "mm/min": 60, "in/h": 25.4, "mm/d": 0.041666666666666664},
	"resolution":   {"dpi": 1, "dpcm": 2.54, "dpmm": 25.4},
	"solidangle":   {"sr": 1, "deg2": 0.00030461741978670857, "sphere": 12.566370614359172},
	"rotation":     {"rad/s": 1, "deg/s": 0.017453292519943295, "rpm": 0.10471975511965977, "turn/s": 6.283185307179586},
	"lengthunit":   {"m": 1, "km": 1000, "cm": 0.01, "mm": 0.001, "ft": 0.3048, "in": 0.0254, "mi": 1609.344},
	"areaunit":     {"m2": 1, "km2": 1000000, "ha": 10000, "acre": 4046.8564224, "ft2": 0.09290304},
	"volumeunit":   {"L": 1, "mL": 0.001, "m3": 1000, "usgal": 3.785411784},
	"massunit":     {"kg": 1, "g": 0.001, "mg": 0.000001, "t": 1000, "lb": 0.45359237, "oz": 0.028349523125},
	"speedunit":    {"m/s": 1, "km/h": 0.2777777777777778, "mph": 0.44704, "knot": 0.5144444444444445},
	"pressureunit": {"Pa": 1, "kPa": 1000, "bar": 100000, "atm": 101325, "psi": 6894.757293168},
	"energyunit":   {"J": 1, "kJ": 1000, "Wh": 3600, "kWh": 3600000, "kcal": 4184},
	"powerunit":    {"W": 1, "kW": 1000, "MW": 1000000, "mW": 0.001},
	"angleunit":    {"deg": 1, "rad": 57.29577951308232, "turn": 360, "grad": 0.9},
	"storageunit":  {"B": 1, "bit": 0.125, "KB": 1000, "MB": 1000000, "GB": 1000000000, "KiB": 1024, "MiB": 1048576, "GiB": 1073741824},
	"bitrate":      {"Mbps": 1, "bps": 0.000001, "Kbps": 0.001, "Gbps": 1000, "MB/s": 8, "MiB/s": 8.388608},
	"frequency":    {"Hz": 1, "kHz": 1000, "MHz": 1000000, "GHz": 1000000000, "rpm": 0.016666666666666666},
	"timeunit":     {"s": 1, "ms": 0.001, "min": 60, "h": 3600, "d": 86400, "week": 604800},
	"density":      {"kg/m3": 1, "g/cm3": 1000, "g/L": 1, "lb/ft3": 16.01846337396},
	"forceunit":    {"N": 1, "kN": 1000, "mN": 0.001, "dyn": 0.00001, "kgf": 9.80665},
	"typography":   {"px": 1, "pt": 1.3333333333333333, "in": 96, "mm": 3.779527559055118, "cm": 37.79527559055118},
}

func dataTool(id, q string) (any, int) {
	bad := "请核对数值范围与示例格式"
	if q == "" {
		return bad, 400
	}
	l, r, _ := strings.Cut(q, ",")
	if table := units[id]; table != nil {
		x, e := strconv.ParseFloat(strings.TrimSpace(l), 64)
		k := table[strings.TrimSpace(r)]
		if e != nil || math.IsNaN(x) || math.Abs(x) > 1e100 || k == 0 {
			return bad, 400
		}
		out := map[string]float64{}
		for key, scale := range table {
			out[key] = x * k / scale
		}
		return out, 200
	}
	switch id {
	case "sortlength", "revlines", "trimlines", "blankcount", "longest", "singleton", "linecounts", "lineescape", "bullet", "checklist", "linehash", "linewords":
		lines := strings.Split(strings.ReplaceAll(q, "\r\n", "\n"), "\n")
		counts := map[string]int{}
		longest := 0
		for _, line := range lines {
			counts[line]++
			longest = max(longest, utf8.RuneCountInString(line))
		}
		switch id {
		case "sortlength":
			lens := make(map[string]int, len(lines))
			for _, l := range lines {
				if _, ok := lens[l]; !ok {
					lens[l] = utf8.RuneCountInString(l)
				}
			}
			slices.SortStableFunc(lines, func(a, b string) int { return lens[a] - lens[b] })
		case "revlines":
			slices.Reverse(lines)
		case "linecounts":
			return counts, 200
		case "blankcount", "linewords":
			out := []int{}
			for i, s := range lines {
				if id == "linewords" {
					out = append(out, len(strings.Fields(s)))
				} else if strings.TrimSpace(s) == "" {
					out = append(out, i+1)
				}
			}
			return out, 200
		default:
			out := []string{}
			for _, s := range lines {
				switch id {
				case "trimlines":
					s = strings.TrimSpace(s)
				case "longest":
					if utf8.RuneCountInString(s) < longest {
						continue
					}
				case "singleton":
					if counts[s] > 1 {
						continue
					}
				case "lineescape":
					b, _ := marshalPlain(s)
					s = string(b)
				case "bullet", "checklist":
					if strings.TrimSpace(s) == "" {
						continue
					}
					if id == "bullet" {
						s = "- " + s
					} else {
						s = "- [ ] " + s
					}
				case "linehash":
					s = fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
				}
				out = append(out, s)
			}
			return out, 200
		}
		return lines, 200
	case "jsonquery":
		v, e := url.ParseQuery(q)
		if e != nil {
			return bad, 400
		}
		return v, 200
	case "jsonvalues", "jsonpairs", "jsoninvert", "jsonomit", "jsonrename", "jsonselect", "jsonkinds":
		m := map[string]any{}
		decoder := json.NewDecoder(strings.NewReader(q))
		decoder.UseNumber()
		if !json.Valid([]byte(q)) || decoder.Decode(&m) != nil || m == nil {
			return "请输入 JSON 对象", 400
		}
		keys := slices.Sorted(maps.Keys(m))
		out := map[string]any{}
		rows := []any{}
		inv := map[string][]string{}
		for _, k := range keys {
			x := m[k]
			switch id {
			case "jsonvalues":
				rows = append(rows, x)
			case "jsonpairs":
				rows = append(rows, []any{k, x})
			case "jsoninvert":
				s, ok := x.(string)
				if !ok {
					return "字段值需为字符串", 400
				}
				inv[s] = append(inv[s], k)
			case "jsonomit":
				if x != nil && x != "" {
					out[k] = x
				}
			case "jsonrename":
				key := strings.ToLower(k)
				if _, ok := out[key]; ok {
					return "键名冲突", 400
				}
				out[key] = x
			case "jsonselect":
				if _, ok := x.(string); ok {
					out[k] = x
				}
			case "jsonkinds":
				switch x.(type) {
				case string:
					out[k] = "string"
				case json.Number:
					out[k] = "number"
				case bool:
					out[k] = "boolean"
				case nil:
					out[k] = "null"
				case []any:
					out[k] = "array"
				default:
					out[k] = "object"
				}
			}
		}
		if id == "jsoninvert" {
			return inv, 200
		}
		if id == "jsonvalues" || id == "jsonpairs" {
			return rows, 200
		}
		return out, 200
	case "abssum", "cumavg", "posneg", "maxsub", "peaks", "valleys", "softmax", "unitvector", "autodiff", "ranksum":
		return numericResult(id, q)
	case "roman":
		n, e := strconv.Atoi(q)
		if e != nil || n < 1 || n > 3999 {
			break
		}
		var b strings.Builder
		for i, v := range []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1} {
			for n >= v {
				n -= v
				b.WriteString([]string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}[i])
			}
		}
		return b.String(), 200
	case "factors":
		n, e := strconv.ParseUint(q, 10, 32)
		if e != nil || n < 2 {
			break
		}
		var a []uint64
		for j := uint64(2); j*j <= n; j++ {
			for n%j == 0 {
				a = append(a, j)
				n /= j
			}
		}
		if n > 1 {
			a = append(a, n)
		}
		return a, 200
	case "weighted":
		var rows [][]*float64
		if json.Unmarshal([]byte(q), &rows) != nil {
			break
		}
		sum, w := 0., 0.
		for _, v := range rows {
			if len(v) != 2 || v[0] == nil || v[1] == nil || *v[1] < 0 || math.Abs(*v[0]) > 1e40 || *v[1] > 1e40 {
				return bad, 400
			}
			sum += (*v[0]) * (*v[1])
			w += *v[1]
		}
		if w > 0 && !math.IsInf(sum/w, 0) {
			return sum / w, 200
		}
	case "circle", "triangle", "quadratic", "percent", "cumsum", "delta", "moving":
		var a []float64
		for _, s := range strings.Split(q, ",") {
			n, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if e != nil || math.IsNaN(n) || math.Abs(n) > 1e40 {
				return bad, 400
			}
			a = append(a, n)
		}
		switch id {
		case "circle":
			if len(a) == 1 && a[0] > 0 {
				return map[string]float64{"area": math.Pi * a[0] * a[0], "perimeter": 2 * math.Pi * a[0]}, 200
			}
		case "triangle":
			if len(a) == 3 {
				slices.Sort(a)
				x, y, z := a[0], a[1], a[2]
				if x+y > z {
					p := (x + y + z) / 2
					return math.Sqrt(p * (p - x) * (p - y) * (p - z)), 200
				}
			}
		case "quadratic":
			if len(a) == 3 && math.Abs(a[0]) > 1e-100 {
				x, y, z := a[0], a[1], a[2]
				d := y*y - 4*x*z
				if d < 0 {
					return []float64{}, 200
				}
				if d == 0 {
					return []float64{-y / (2 * x)}, 200
				}
				t := -0.5 * (y + math.Copysign(math.Sqrt(d), y))
				return []float64{t / x, z / t}, 200
			}
		case "percent":
			if len(a) == 2 && math.Abs(a[0]) > 1e-100 {
				return 100 * (a[1] - a[0]) / a[0], 200
			}
		case "cumsum":
			for i := 1; i < len(a); i++ {
				a[i] += a[i-1]
			}
			return a, 200
		case "delta":
			if len(a) > 1 {
				for i := len(a) - 1; i > 0; i-- {
					a[i] -= a[i-1]
				}
				return a[1:], 200
			}
		case "moving":
			size := a[0]
			n := int(size)
			a = a[1:]
			if n < 1 || n > len(a) || float64(n) != size {
				break
			}
			var out []float64
			var sum float64
			for i, v := range a {
				sum += v
				if i >= n {
					sum -= a[i-n]
				}
				if i+1 >= n {
					out = append(out, sum/float64(n))
				}
			}
			return out, 200
		}
	case "jsonpath":
		var x json.RawMessage = []byte(r)
		for _, k := range strings.Split(l, ".") {
			var m map[string]json.RawMessage
			if json.Unmarshal(x, &m) != nil || m[k] == nil {
				return bad, 400
			}
			x = m[k]
		}
		return x, 200
	case "jsonflat":
		var root map[string]any
		d := json.NewDecoder(strings.NewReader(q))
		d.UseNumber()
		if !json.Valid([]byte(q)) || d.Decode(&root) != nil || root == nil {
			break
		}
		out := map[string]any{}
		var walk func(string, map[string]any)
		walk = func(prefix string, m map[string]any) {
			for k, v := range m {
				p := prefix + "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(k)
				if child, ok := v.(map[string]any); ok && len(child) > 0 {
					walk(p, child)
				} else {
					out[p] = v
				}
			}
		}
		walk("", root)
		return out, 200
	case "jsoncsv":
		var a []map[string]json.RawMessage
		if json.Unmarshal([]byte(q), &a) != nil || len(a) == 0 || len(a[0]) == 0 {
			break
		}
		var keys []string
		for k := range a[0] {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		rows := [][]string{keys}
		for _, row := range a {
			if len(row) != len(keys) {
				return bad, 400
			}
			var cells []string
			for _, key := range keys {
				raw := row[key]
				if len(raw) == 0 {
					return bad, 400
				}
				s := string(raw)
				if raw[0] == '"' {
					if json.Unmarshal(raw, &s) != nil {
						return bad, 400
					}
				}
				cells = append(cells, s)
			}
			rows = append(rows, cells)
		}
		var b strings.Builder
		if csv.NewWriter(&b).WriteAll(rows) == nil {
			return b.String(), 200
		}
	case "csvjson", "markdown":
		rows, e := csv.NewReader(strings.NewReader(q)).ReadAll()
		if e != nil || len(rows) == 0 {
			break
		}
		if id == "markdown" {
			var b strings.Builder
			for i, row := range rows {
				for j, v := range row {
					row[j] = mdCellReplacer.Replace(v)
				}
				fmt.Fprintf(&b, "| %s |\n", strings.Join(row, " | "))
				if i == 0 {
					b.WriteString(strings.Repeat("| --- ", len(row)) + "|\n")
				}
			}
			return b.String(), 200
		}
		seen := map[string]bool{}
		for _, k := range rows[0] {
			if seen[k] || strings.TrimSpace(k) == "" {
				return bad, 400
			}
			seen[k] = true
		}
		result := []map[string]string{}
		for _, row := range rows[1:] {
			m := map[string]string{}
			for i, k := range rows[0] {
				m[k] = row[i]
			}
			result = append(result, m)
		}
		return result, 200
	case "listchunk", "ndjson":
		n := 0
		if id == "listchunk" {
			v, e := strconv.Atoi(l)
			if e != nil || v < 1 || v > 4096 {
				break
			}
			n = v
			q = r
		}
		var a []json.RawMessage
		if json.Unmarshal([]byte(q), &a) != nil || a == nil {
			break
		}
		if n > 0 {
			chunks := slices.Collect(slices.Chunk(a, n))
			if chunks == nil {
				chunks = [][]json.RawMessage{}
			}
			return chunks, 200
		}
		var b strings.Builder
		for _, v := range a {
			if e := json.NewEncoder(&b).Encode(v); e != nil {
				return bad, 400
			}
		}
		return b.String(), 200
	case "mimeparts":
		if s, m, e := mime.ParseMediaType(q); e == nil && strings.Contains(s, "/") {
			return map[string]any{"type": s, "params": m}, 200
		}
	case "maildate":
		if d, e := mail.ParseDate(q); e == nil {
			return d.UTC().Format(time.RFC3339), 200
		}
	case "slugcn":
		if s := pinyin.LazyPinyin(q, pinyin.NewArgs()); len(s) > 0 {
			return strings.Join(s, "-"), 200
		}
	case "hanratio":
		n, total := 0, 0
		for _, c := range q {
			if !unicode.IsSpace(c) {
				total++
			}
			if unicode.Is(unicode.Han, c) {
				n++
			}
		}
		if total > 0 {
			return 100 * float64(n) / float64(total), 200
		}
	case "intersect":
		x, y, ok := strings.Cut(strings.ReplaceAll(q, "\r\n", "\n"), "\n---\n")
		if !ok {
			break
		}
		set := map[string]bool{}
		for _, s := range strings.Split(y, "\n") {
			set[s] = true
		}
		out := []string{}
		for _, s := range strings.Split(x, "\n") {
			if set[s] && s != "" {
				out = append(out, s)
				delete(set, s)
			}
		}
		return out, 200
	case "shuffle":
		a := strings.Split(strings.ReplaceAll(q, "\r\n", "\n"), "\n")
		rand.Shuffle(len(a), func(i, j int) { a[i], a[j] = a[j], a[i] })
		return a, 200
	case "linefilter":
		if l != "" && r != "" {
			out := []string{}
			for _, s := range strings.Split(r, "\n") {
				s = strings.TrimSuffix(s, "\r")
				if strings.Contains(s, l) {
					out = append(out, s)
				}
			}
			return out, 200
		}
	}
	return bad, 400
}
