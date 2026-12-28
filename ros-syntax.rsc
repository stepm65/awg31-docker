# Only parses the commands of our scripts, line by line, and runs none of them
{
:local bad 0
:local num 0
:put ("syntax test, RouterOS " . [/system/resource/get version])
:for part from=1 to=4 do={
  :local res [/tool/fetch url=("https://raw.githubusercontent.com/stepm65/awg31-docker/ros-syntax-test/ros-syntax-" . $part . ".txt") output=user as-value]
  :local txt ($res->"data")
  :local pos [:find $txt "\n"]
  :while ([:typeof $pos] = "num") do={
    :local cmd [:pick $txt 0 $pos]
    :set txt [:pick $txt ($pos + 1) [:len $txt]]
    :set num ($num + 1)
    :do { :local parsed [:parse $cmd] } on-error={ :set bad ($bad + 1); :put ("BAD " . $num) }
    :set pos [:find $txt "\n"]
  }
  :put ("part " . $part . " of 4")
}
:put ("tested " . $num . " of 1314, bad " . $bad)
}
