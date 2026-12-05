# Earnify Bot - Setup Guide (Hinglish)

## Kya naya hai (original repo se)
- **Admin panel**: bot mein `/admin` bhejo -> Channels -> **Add Channel** / **Remove**. Channels database mein save hote hain, restart ke baad bhi rehte hain
- 4-5 channels ya jitne chaho add karo. User ko ek hi message mein **sab missing channels ke Join buttons** dikhte hain
- Channel add karte waqt bot check karta hai ki wo us channel mein **admin** hai ya nahi
- Paise ab **rupees (₹)** mein hain: har refer par **₹10**, joining bonus **₹15**, minimum withdrawal **₹50**
  (Railway Variables mein `REFERRAL_REWARD`, `JOINING_BONUS`, `MIN_WITHDRAW` daalke badal sakte ho, na daalo to ye default chalenge)
- Account number ki jagah **UPI ID** (`/upi name@bank` ya Wallet > Set UPI ID)
- **Copy Link** button: link tap karke copy hota hai, saath mein Share button bhi
- Time ke hisaab se greeting (Good Morning / Afternoon / Evening)
- Withdraw request par owner ko **Mark as Paid** aur **Reject & Refund** buttons milte hain
- Public channel ka join link ab username se ban jaata hai
- Original author ki IDs `.env` se hata di gayi hain

## Step 1 - Cheezein jo aapko banani hain
1. **Bot token**: Telegram mein @BotFather -> `/newbot` -> token copy karo
2. **MongoDB**: mongodb.com/atlas pe free cluster (M0) banao -> Database Access mein user+password banao ->
   Network Access mein `0.0.0.0/0` allow karo -> Connect -> Drivers -> connection string copy karo
   (string mein `<password>` ki jagah apna password daalo)
3. **Apni Telegram ID**: @userinfobot ko `/start` bhejo

## Step 2 - `.env` file bharo
```
TOKEN=<BotFather wala token>
MONGO_URI=<Atlas connection string>
OWNER_ID=<aapki Telegram ID>
LOGGER_ID=<aapki Telegram ID>
REFERRAL_REWARD=10
JOINING_BONUS=15
MIN_WITHDRAW=50
```
(Last teen lines optional hain.) `FSUB_IDS`, `SECRET_TOKEN`, `WEBHOOK_URL`, `PORT` **khali** chhodo. Channels ab bot ke andar se add honge.

## Step 3A - Apne computer pe chalao (testing)
1. Go install karo (go.dev/dl, version 1.23.4 ya naya)
2. Is folder mein terminal kholo:
   ```
   go build -o earnify .
   ./earnify          (Windows: earnify.exe)
   ```
3. Terminal mein "Connected to MongoDB" dikhna chahiye

## Step 3B - Railway pe deploy karo (24x7)
1. Is folder ko apne GitHub account pe naye **private** repo mein push karo
   (`.env` file push NAHI hoti, `.gitignore` usse rok deta hai - bilkul sahi hai)
2. Railway -> New Project -> Deploy from GitHub repo -> apna repo chuno (Dockerfile apne aap detect hota hai)
3. Railway ke **Variables** tab mein `.env` ki values daalo
4. Deploy hone ke baad **Logs** mein "Connected to MongoDB" dikhna chahiye

## Step 4 - Channels add karo (bot ke andar)
1. Pehle bot ko apne har channel mein **Admin** banao
2. Bot mein `/admin` bhejo (sirf `OWNER_ID` wala user chala sakta hai)
3. **Channels -> Add Channel** dabao aur channel ID bhejo (jaise `-1001234567890`)
   - ID nikalne ke liye channel ki koi post @RawDataBot ko forward karo, ya shortcut: `/addchannel -1001234567890`
4. Bot khud check karta hai ki wo us channel mein admin hai. Nahi hoga to error dega
5. Channel hatana ho to **Channels** mein us channel ke saamne **Remove** dabao

## Zaroori baatein
- Token ya Mongo password kisi ko mat bhejo, GitHub pe public mat daalo. Leak ho jaye to BotFather mein `/revoke` karo
- Withdraw request `LOGGER_ID` wali chat mein aati hai. Pehle UPI se payment karo, phir **Mark as Paid** dabao. Nahi dena ho to **Reject & Refund** dabao
- Bot kisi channel se hata diya ya admin nahi raha to wo channel check fail hoga aur users ko error aayega. Aise channel ko panel se Remove kar do
- Bot sirf polling mode mein chalta hai jab `WEBHOOK_URL` khali ho. Railway `PORT` khud set karta hai, usse koi dikkat nahi
